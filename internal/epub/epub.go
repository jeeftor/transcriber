// Package epub provides a small, dependency-free EPUB reader intended for
// extracting reading-order text and vocabulary candidates.
package epub

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path"
	"sort"
	"strings"
)

const (
	// DefaultMaxContentBytes bounds one decompressed content document.
	DefaultMaxContentBytes int64 = 32 << 20
	// DefaultMaxTotalTextBytes bounds the text retained across all documents.
	DefaultMaxTotalTextBytes int64 = 128 << 20
)

var (
	// ErrNoContainer is returned when the archive lacks META-INF/container.xml.
	ErrNoContainer = errors.New("epub: META-INF/container.xml not found")
	// ErrNoRootfile is returned when container.xml does not name an OPF package.
	ErrNoRootfile = errors.New("epub: OPF rootfile not found")
)

// ParseOptions controls safety limits used while parsing an EPUB archive.
type ParseOptions struct {
	// MaxContentBytes is the maximum decompressed size accepted for an OPF,
	// navigation, or XHTML content file. Zero uses DefaultMaxContentBytes.
	MaxContentBytes int64
	// MaxTotalTextBytes bounds the combined extracted text. Zero uses
	// DefaultMaxTotalTextBytes.
	MaxTotalTextBytes int64
}

func (o ParseOptions) withDefaults() ParseOptions {
	if o.MaxContentBytes <= 0 {
		o.MaxContentBytes = DefaultMaxContentBytes
	}
	if o.MaxTotalTextBytes <= 0 {
		o.MaxTotalTextBytes = DefaultMaxTotalTextBytes
	}
	return o
}

// Metadata contains commonly useful Dublin Core metadata from the OPF.
type Metadata struct {
	Title       string
	Creator     string
	Language    string
	Identifier  string
	Description string
	Publisher   string
}

// UnmarshalXML extracts Dublin Core metadata by local element name. EPUBs use
// several namespace prefixes in the wild; local-name matching keeps this small
// parser tolerant without claiming complete OPF metadata support.
func (m *Metadata) UnmarshalXML(dec *xml.Decoder, start xml.StartElement) error {
	for {
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			var value string
			if err := dec.DecodeElement(&value, &t); err != nil {
				return err
			}
			value = strings.TrimSpace(value)
			switch strings.ToLower(t.Name.Local) {
			case "title":
				if m.Title == "" {
					m.Title = value
				}
			case "creator":
				if m.Creator == "" {
					m.Creator = value
				}
			case "language":
				if m.Language == "" {
					m.Language = value
				}
			case "identifier":
				if m.Identifier == "" {
					m.Identifier = value
				}
			case "description":
				if m.Description == "" {
					m.Description = value
				}
			case "publisher":
				if m.Publisher == "" {
					m.Publisher = value
				}
			}
		case xml.EndElement:
			if t.Name == start.Name {
				return nil
			}
		}
	}
}

// Document is one XHTML/html content document in spine reading order.
type Document struct {
	// Href is the archive path resolved from the OPF directory.
	Href      string
	MediaType string
	Text      string
	Index     int
}

// Chapter is a navigation entry extracted from an EPUB 3 NAV document or an
// EPUB 2 NCX. Href is normalized relative to the OPF directory when possible.
type Chapter struct {
	Title string
	Href  string
	Level int
}

// Book is the parsed subset of an EPUB needed by transcription-correction
// experiments. It intentionally does not model every EPUB feature.
type Book struct {
	Metadata  Metadata
	OPFPath   string
	Documents []Document
	Chapters  []Chapter
}

// Open parses an EPUB file with default safety limits.
func Open(filename string) (*Book, error) {
	zr, err := zip.OpenReader(filename)
	if err != nil {
		return nil, fmt.Errorf("epub: open zip: %w", err)
	}
	defer zr.Close()
	return parseZip(&zr.Reader, ParseOptions{})
}

// Parse parses an EPUB zip from memory or another ReaderAt using default
// safety limits. size is the exact byte length of the zip data.
func Parse(r io.ReaderAt, size int64) (*Book, error) {
	return ParseWithOptions(r, size, ParseOptions{})
}

// ParseWithOptions parses an EPUB zip with explicit safety limits.
func ParseWithOptions(r io.ReaderAt, size int64, opts ParseOptions) (*Book, error) {
	zr, err := zip.NewReader(r, size)
	if err != nil {
		return nil, fmt.Errorf("epub: open zip: %w", err)
	}
	return parseZip(zr, opts)
}

func parseZip(zr *zip.Reader, opts ParseOptions) (*Book, error) {
	opts = opts.withDefaults()
	files := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		name := normalizeZipPath(f.Name)
		if name != "" {
			files[name] = f
		}
	}

	containerFile, ok := files["META-INF/container.xml"]
	if !ok {
		return nil, ErrNoContainer
	}
	containerBytes, err := readZipFile(containerFile, opts.MaxContentBytes)
	if err != nil {
		return nil, fmt.Errorf("epub: read container.xml: %w", err)
	}
	opfPath, err := parseContainer(containerBytes)
	if err != nil {
		return nil, err
	}
	opfPath = normalizeZipPath(opfPath)
	opfFile, ok := files[opfPath]
	if !ok {
		return nil, fmt.Errorf("epub: OPF %q not found", opfPath)
	}
	opfBytes, err := readZipFile(opfFile, opts.MaxContentBytes)
	if err != nil {
		return nil, fmt.Errorf("epub: read OPF: %w", err)
	}
	opf, err := parseOPF(opfBytes)
	if err != nil {
		return nil, fmt.Errorf("epub: parse OPF: %w", err)
	}

	base := path.Dir(opfPath)
	if base == "." {
		base = ""
	}
	manifest := make(map[string]opfItem, len(opf.Manifest.Items))
	for _, item := range opf.Manifest.Items {
		manifest[item.ID] = item
	}

	book := &Book{Metadata: opf.Metadata, OPFPath: opfPath}
	var total int64
	spineIndex := 0
	for _, ref := range opf.Spine.ItemRefs {
		if strings.EqualFold(ref.Linear, "no") {
			continue
		}
		item, ok := manifest[ref.IDRef]
		if !ok || !isHTMLContent(item.MediaType, item.Href) {
			continue
		}
		href := resolveHref(base, item.Href)
		f, ok := files[href]
		if !ok {
			// Missing content is a malformed input error because spine text is core data.
			return nil, fmt.Errorf("epub: spine document %q not found", href)
		}
		data, err := readZipFile(f, opts.MaxContentBytes)
		if err != nil {
			return nil, fmt.Errorf("epub: read spine document %q: %w", href, err)
		}
		text := ExtractText(data)
		total += int64(len(text))
		if total > opts.MaxTotalTextBytes {
			return nil, fmt.Errorf("epub: extracted text exceeds %d bytes", opts.MaxTotalTextBytes)
		}
		book.Documents = append(book.Documents, Document{
			Href: href, MediaType: item.MediaType, Text: text, Index: spineIndex,
		})
		spineIndex++
	}

	book.Chapters = extractChapters(files, base, manifest, opts)
	return book, nil
}

func normalizeZipPath(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	if strings.HasPrefix(name, "/") {
		return ""
	}
	clean := path.Clean(name)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return ""
	}
	return clean
}

func readZipFile(f *zip.File, maxBytes int64) ([]byte, error) {
	if int64(f.UncompressedSize64) > maxBytes {
		return nil, fmt.Errorf("decompressed size %d exceeds limit %d", f.UncompressedSize64, maxBytes)
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	// maxBytes+1 lets us detect archives whose header understates output size.
	data, err := io.ReadAll(io.LimitReader(rc, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("decompressed data exceeds limit %d", maxBytes)
	}
	return data, nil
}

func parseContainer(data []byte) (string, error) {
	var c struct {
		Rootfiles []struct {
			FullPath string `xml:"full-path,attr"`
		} `xml:"rootfiles>rootfile"`
	}
	if err := xml.Unmarshal(data, &c); err != nil {
		return "", fmt.Errorf("epub: parse container.xml: %w", err)
	}
	for _, rf := range c.Rootfiles {
		if rf.FullPath != "" {
			return rf.FullPath, nil
		}
	}
	return "", ErrNoRootfile
}

type opfItem struct {
	ID         string `xml:"id,attr"`
	Href       string `xml:"href,attr"`
	MediaType  string `xml:"media-type,attr"`
	Properties string `xml:"properties,attr"`
}

type opfPackage struct {
	Metadata Metadata `xml:"metadata"`
	Manifest struct {
		Items []opfItem `xml:"item"`
	} `xml:"manifest"`
	Spine struct {
		ItemRefs []struct {
			IDRef  string `xml:"idref,attr"`
			Linear string `xml:"linear,attr"`
		} `xml:"itemref"`
	} `xml:"spine"`
}

func parseOPF(data []byte) (*opfPackage, error) {
	var p opfPackage
	if err := xml.Unmarshal(data, &p); err != nil {
		return nil, err
	}
	return &p, nil
}

func isHTMLContent(mediaType, href string) bool {
	mt := strings.ToLower(strings.TrimSpace(mediaType))
	if mt == "application/xhtml+xml" || mt == "text/html" {
		return true
	}
	lower := strings.ToLower(href)
	return mt == "" && (strings.HasSuffix(lower, ".xhtml") || strings.HasSuffix(lower, ".html") || strings.HasSuffix(lower, ".htm"))
}

func resolveHref(base, href string) string {
	href = strings.ReplaceAll(strings.TrimSpace(href), "\\", "/")
	if unescaped, err := url.PathUnescape(href); err == nil {
		href = unescaped
	}
	href = strings.TrimPrefix(href, "/")
	if base == "" {
		return normalizeZipPath(href)
	}
	return normalizeZipPath(path.Join(base, href))
}

func splitHref(href string) (file, fragment string) {
	if i := strings.IndexByte(href, '#'); i >= 0 {
		return href[:i], href[i+1:]
	}
	return href, ""
}

// ExtractText tokenizes XHTML/html-ish input and returns visible-ish text.
// Script and style subtrees are omitted. It is deliberately not a full HTML5
// parser, but handles ordinary EPUB XHTML and entity references well.
func ExtractText(data []byte) string {
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = false
	dec.AutoClose = xml.HTMLAutoClose
	dec.Entity = xml.HTMLEntity

	var b strings.Builder
	skipDepth := 0
	pendingSpace := false

	putSpace := func() {
		if b.Len() > 0 {
			pendingSpace = true
		}
	}
	writeText := func(s string) {
		fields := strings.Fields(s)
		if len(fields) == 0 {
			if strings.ContainsAny(s, " \t\r\n") && b.Len() > 0 {
				pendingSpace = true
			}
			return
		}
		for _, field := range fields {
			if pendingSpace && b.Len() > 0 {
				b.WriteByte(' ')
			}
			b.WriteString(field)
			pendingSpace = true
		}
	}

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			break // malformed HTML: retain text tokenized so far
		}
		switch t := tok.(type) {
		case xml.StartElement:
			name := strings.ToLower(t.Name.Local)
			if name == "script" || name == "style" {
				skipDepth++
				continue
			}
			if skipDepth == 0 && isBlockElement(name) {
				putSpace()
			}
		case xml.EndElement:
			name := strings.ToLower(t.Name.Local)
			if name == "script" || name == "style" {
				if skipDepth > 0 {
					skipDepth--
				}
				continue
			}
			if skipDepth == 0 && isBlockElement(name) {
				putSpace()
			}
		case xml.CharData:
			if skipDepth == 0 {
				writeText(string(t))
			}
		}
	}
	return strings.TrimSpace(b.String())
}

func isBlockElement(name string) bool {
	switch name {
	case "address", "article", "aside", "blockquote", "br", "caption", "dd", "div", "dl", "dt", "figcaption", "figure", "footer", "h1", "h2", "h3", "h4", "h5", "h6", "header", "hr", "li", "main", "nav", "ol", "p", "pre", "section", "table", "td", "th", "tr", "ul":
		return true
	default:
		return false
	}
}

func extractChapters(files map[string]*zip.File, base string, manifest map[string]opfItem, opts ParseOptions) []Chapter {
	var chapters []Chapter
	seen := make(map[string]bool)
	add := func(title, href string, level int, relBase string) {
		title = strings.Join(strings.Fields(title), " ")
		if title == "" || href == "" {
			return
		}
		file, frag := splitHref(href)
		resolved := resolveHref(relBase, file)
		if frag != "" {
			resolved += "#" + frag
		}
		key := resolved + "\x00" + title
		if seen[key] {
			return
		}
		seen[key] = true
		chapters = append(chapters, Chapter{Title: title, Href: resolved, Level: level})
	}

	for _, item := range sortedManifestItems(manifest) {
		props := strings.Fields(item.Properties)
		isNav := false
		for _, p := range props {
			if p == "nav" {
				isNav = true
				break
			}
		}
		if !isNav || !isHTMLContent(item.MediaType, item.Href) {
			continue
		}
		navPath := resolveHref(base, item.Href)
		f, ok := files[navPath]
		if !ok {
			continue
		}
		data, err := readZipFile(f, opts.MaxContentBytes)
		if err != nil {
			continue
		}
		navBase := path.Dir(navPath)
		if navBase == "." {
			navBase = ""
		}
		for _, link := range extractHTMLLinks(data) {
			add(link.Text, link.Href, 1, navBase)
		}
	}

	// EPUB 2 NCX fallback. Prefer the NCX when no NAV links were found.
	if len(chapters) == 0 {
		for _, item := range sortedManifestItems(manifest) {
			if strings.ToLower(item.MediaType) != "application/x-dtbncx+xml" && !strings.HasSuffix(strings.ToLower(item.Href), ".ncx") {
				continue
			}
			ncxPath := resolveHref(base, item.Href)
			f, ok := files[ncxPath]
			if !ok {
				continue
			}
			data, err := readZipFile(f, opts.MaxContentBytes)
			if err != nil {
				continue
			}
			ncxBase := path.Dir(ncxPath)
			if ncxBase == "." {
				ncxBase = ""
			}
			for _, point := range parseNCX(data) {
				add(point.Title, point.Href, point.Level, ncxBase)
			}
		}
	}

	return append([]Chapter(nil), chapters...)
}

func sortedManifestItems(manifest map[string]opfItem) []opfItem {
	ids := make([]string, 0, len(manifest))
	for id := range manifest {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	items := make([]opfItem, 0, len(ids))
	for _, id := range ids {
		items = append(items, manifest[id])
	}
	return items
}

// Text returns all spine document text concatenated in reading order.
func (b *Book) Text() string {
	if b == nil {
		return ""
	}
	var out strings.Builder
	for _, doc := range b.Documents {
		if out.Len() > 0 && doc.Text != "" {
			out.WriteByte('\n')
		}
		out.WriteString(doc.Text)
	}
	return out.String()
}

type htmlLink struct {
	Href string
	Text string
}

func extractHTMLLinks(data []byte) []htmlLink {
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = false
	dec.AutoClose = xml.HTMLAutoClose
	dec.Entity = xml.HTMLEntity

	var links []htmlLink
	type openLink struct {
		href string
		text strings.Builder
	}
	var stack []openLink

	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if strings.EqualFold(t.Name.Local, "a") {
				href := ""
				for _, a := range t.Attr {
					if strings.EqualFold(a.Name.Local, "href") {
						href = a.Value
						break
					}
				}
				stack = append(stack, openLink{href: href})
			}
		case xml.CharData:
			for i := range stack {
				stack[i].text.WriteString(string(t))
			}
		case xml.EndElement:
			if strings.EqualFold(t.Name.Local, "a") && len(stack) > 0 {
				link := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				links = append(links, htmlLink{Href: link.href, Text: link.text.String()})
			}
		}
	}
	return links
}

type ncxPoint struct {
	Title string
	Href  string
	Level int
}

type ncxNavPoint struct {
	NavLabel struct {
		Text string `xml:"text"`
	} `xml:"navLabel"`
	Content struct {
		Src string `xml:"src,attr"`
	} `xml:"content"`
	Children []ncxNavPoint `xml:"navPoint"`
}

// parseNCX uses encoding/xml's recursive struct support. It handles normal
// EPUB 2 navMaps while intentionally ignoring play ordering and page targets.
func parseNCX(data []byte) []ncxPoint {
	var doc struct {
		NavMap struct {
			Points []ncxNavPoint `xml:"navPoint"`
		} `xml:"navMap"`
	}
	if err := xml.Unmarshal(data, &doc); err != nil {
		return nil
	}
	var out []ncxPoint
	var walk func(points []ncxNavPoint, level int)
	walk = func(points []ncxNavPoint, level int) {
		for _, p := range points {
			out = append(out, ncxPoint{
				Title: strings.Join(strings.Fields(p.NavLabel.Text), " "),
				Href:  p.Content.Src,
				Level: level,
			})
			walk(p.Children, level+1)
		}
	}
	walk(doc.NavMap.Points, 1)
	return out
}
