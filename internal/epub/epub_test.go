package epub

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

func makeEPUB(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	// Stable order makes test archives deterministic.
	for i := 0; i < len(names); i++ {
		for j := i + 1; j < len(names); j++ {
			if names[j] < names[i] {
				names[i], names[j] = names[j], names[i]
			}
		}
	}
	for _, name := range names {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, files[name]); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func parseTestEPUB(t *testing.T, files map[string]string) *Book {
	t.Helper()
	data := makeEPUB(t, files)
	book, err := Parse(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	return book
}

func basicFiles() map[string]string {
	return map[string]string{
		"META-INF/container.xml": `<?xml version="1.0"?>
<container xmlns="urn:oasis:names:tc:opendocument:xmlns:container" version="1.0">
  <rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles>
</container>`,
		"OEBPS/content.opf": `<?xml version="1.0"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="id">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:title>The Northern Fire</dc:title>
    <dc:creator>Jane Writer</dc:creator>
    <dc:language>en</dc:language>
    <dc:identifier id="id">urn:test:northern-fire</dc:identifier>
    <dc:publisher>Test House</dc:publisher>
    <dc:description>A test book.</dc:description>
  </metadata>
  <manifest>
    <item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>
    <item id="c1" href="text/ch1.xhtml" media-type="application/xhtml+xml"/>
    <item id="c2" href="text/ch2.xhtml" media-type="application/xhtml+xml"/>
  </manifest>
  <spine><itemref idref="c1"/><itemref idref="c2"/></spine>
</package>`,
		"OEBPS/nav.xhtml": `<html xmlns="http://www.w3.org/1999/xhtml"><body><nav epub:type="toc"><ol>
<li><a href="text/ch1.xhtml">Arrival in Reykjavík</a></li>
<li><a href="text/ch2.xhtml#top">The Obsidian Gate</a></li>
</ol></nav></body></html>`,
		"OEBPS/text/ch1.xhtml": `<html xmlns="http://www.w3.org/1999/xhtml"><head><style>p{color:red}</style><script>ignored()</script></head><body><h1>Arrival</h1><p>Reykjavík was cold. Jón Þorsson met Brynhildur at the Obsidian Gate.</p></body></html>`,
		"OEBPS/text/ch2.xhtml": `<html xmlns="http://www.w3.org/1999/xhtml"><body><p>The Obsidian Gate opened for the Dragon of Akureyri.</p><p>Éowyn watched.</p></body></html>`,
	}
}

func TestParseEPUBReadingOrderMetadataAndChapters(t *testing.T) {
	book := parseTestEPUB(t, basicFiles())

	if book.OPFPath != "OEBPS/content.opf" {
		t.Fatalf("OPFPath = %q", book.OPFPath)
	}
	if book.Metadata.Title != "The Northern Fire" || book.Metadata.Creator != "Jane Writer" || book.Metadata.Language != "en" {
		t.Fatalf("unexpected metadata: %+v", book.Metadata)
	}
	if len(book.Documents) != 2 {
		t.Fatalf("len(Documents) = %d", len(book.Documents))
	}
	if book.Documents[0].Href != "OEBPS/text/ch1.xhtml" || book.Documents[1].Href != "OEBPS/text/ch2.xhtml" {
		t.Fatalf("reading order hrefs = %q, %q", book.Documents[0].Href, book.Documents[1].Href)
	}
	if book.Documents[0].Index != 0 || book.Documents[1].Index != 1 {
		t.Fatalf("bad indexes: %+v", book.Documents)
	}
	text := book.Documents[0].Text
	if !strings.Contains(text, "Reykjavík was cold") || !strings.Contains(text, "Obsidian Gate") {
		t.Fatalf("text missing expected content: %q", text)
	}
	if strings.Contains(text, "ignored") || strings.Contains(text, "color:red") {
		t.Fatalf("script/style leaked into text: %q", text)
	}

	if len(book.Chapters) != 2 {
		t.Fatalf("len(Chapters) = %d: %+v", len(book.Chapters), book.Chapters)
	}
	if book.Chapters[0].Title != "Arrival in Reykjavík" || book.Chapters[0].Href != "OEBPS/text/ch1.xhtml" {
		t.Fatalf("unexpected first chapter: %+v", book.Chapters[0])
	}
	if book.Chapters[1].Href != "OEBPS/text/ch2.xhtml#top" {
		t.Fatalf("unexpected second chapter href: %+v", book.Chapters[1])
	}
}

func TestParseNCXFallback(t *testing.T) {
	files := basicFiles()
	delete(files, "OEBPS/nav.xhtml")
	files["OEBPS/content.opf"] = strings.Replace(files["OEBPS/content.opf"], `<item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>`, `<item id="ncx" href="toc.ncx" media-type="application/x-dtbncx+xml"/>`, -1)
	files["OEBPS/toc.ncx"] = `<?xml version="1.0"?><ncx xmlns="http://www.daisy.org/z3986/2005/ncx/"><navMap>
<navPoint id="n1"><navLabel><text>One</text></navLabel><content src="text/ch1.xhtml"/></navPoint>
<navPoint id="n2"><navLabel><text>Two</text></navLabel><content src="text/ch2.xhtml"/><navPoint id="n2a"><navLabel><text>Two A</text></navLabel><content src="text/ch2.xhtml#a"/></navPoint></navPoint>
</navMap></ncx>`

	book := parseTestEPUB(t, files)
	if len(book.Chapters) != 3 {
		t.Fatalf("len(Chapters) = %d: %+v", len(book.Chapters), book.Chapters)
	}
	if book.Chapters[2].Title != "Two A" || book.Chapters[2].Level != 2 || book.Chapters[2].Href != "OEBPS/text/ch2.xhtml#a" {
		t.Fatalf("nested chapter not flattened correctly: %+v", book.Chapters)
	}
}

func TestExtractTextMalformedNonStrictHTML(t *testing.T) {
	text := ExtractText([]byte(`<html><body><p>Halló &amp; velkomin<b>bold<div>next<br>line<script>bad()</script></body>`))
	for _, want := range []string{"Halló", "velkomin", "bold", "next", "line"} {
		if !strings.Contains(text, want) {
			t.Errorf("text %q missing %q", text, want)
		}
	}
	if strings.Contains(text, "bad") {
		t.Errorf("script leaked: %q", text)
	}
}

func TestMalformedEPUBs(t *testing.T) {
	t.Run("missing container", func(t *testing.T) {
		data := makeEPUB(t, map[string]string{"x": "y"})
		_, err := Parse(bytes.NewReader(data), int64(len(data)))
		if !errors.Is(err, ErrNoContainer) {
			t.Fatalf("error = %v, want ErrNoContainer", err)
		}
	})

	t.Run("bad container xml", func(t *testing.T) {
		data := makeEPUB(t, map[string]string{"META-INF/container.xml": `<container>`})
		_, err := Parse(bytes.NewReader(data), int64(len(data)))
		if err == nil || !strings.Contains(err.Error(), "container.xml") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("rootfile missing target", func(t *testing.T) {
		data := makeEPUB(t, map[string]string{"META-INF/container.xml": `<container><rootfiles><rootfile full-path="missing.opf"/></rootfiles></container>`})
		_, err := Parse(bytes.NewReader(data), int64(len(data)))
		if err == nil || !strings.Contains(err.Error(), "missing.opf") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("missing spine document", func(t *testing.T) {
		files := basicFiles()
		delete(files, "OEBPS/text/ch2.xhtml")
		data := makeEPUB(t, files)
		_, err := Parse(bytes.NewReader(data), int64(len(data)))
		if err == nil || !strings.Contains(err.Error(), "spine document") {
			t.Fatalf("error = %v", err)
		}
	})
}

func TestContentSizeLimit(t *testing.T) {
	files := basicFiles()
	data := makeEPUB(t, files)
	_, err := ParseWithOptions(bytes.NewReader(data), int64(len(data)), ParseOptions{MaxContentBytes: 20, MaxTotalTextBytes: 1000})
	if err == nil || !strings.Contains(err.Error(), "exceeds limit") {
		t.Fatalf("error = %v", err)
	}
}
