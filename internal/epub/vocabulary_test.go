package epub

import "testing"

func termMap(terms []Term) map[string]Term {
	m := make(map[string]Term, len(terms))
	for _, term := range terms {
		m[term.Text] = term
	}
	return m
}

func TestExtractVocabularyUnicodeAndMultiword(t *testing.T) {
	text := `Reykjavík woke slowly. Jón Þorsson met Brynhildur at the Obsidian Gate.
The Obsidian Gate stood beyond Akureyri. Éowyn carried Narsil, and Legolas Greenleaf followed.
lowercase ðalar-term and naive ascii words should not distract us.`

	terms := termMap(ExtractVocabulary(text))
	checks := []struct {
		name  string
		count int
		kind  TermKind
	}{
		{"Reykjavík", 1, TermCapitalized | TermNonASCII},
		{"Jón", 1, TermCapitalized | TermNonASCII},
		{"Þorsson", 1, TermCapitalized | TermNonASCII},
		{"Obsidian Gate", 2, TermCapitalized | TermMultiword},
		{"Akureyri", 1, TermCapitalized},
		{"Éowyn", 1, TermCapitalized | TermNonASCII},
		{"Legolas Greenleaf", 1, TermCapitalized | TermMultiword},
		{"ðalar-term", 1, TermNonASCII},
	}
	for _, check := range checks {
		term, ok := terms[check.name]
		if !ok {
			t.Errorf("missing term %q", check.name)
			continue
		}
		if term.Count != check.count {
			t.Errorf("%q count = %d, want %d", check.name, term.Count, check.count)
		}
		if term.Kind&check.kind != check.kind {
			t.Errorf("%q kind = %v, want bits %v", check.name, term.Kind, check.kind)
		}
	}
	if _, ok := terms["ascii"]; ok {
		t.Errorf("lowercase ASCII token incorrectly extracted")
	}
}

func TestExtractVocabularyConnectorPhraseAndHyphen(t *testing.T) {
	terms := termMap(ExtractVocabulary(`The Minister of Magic met Aelric Storm-Blade. The Minister of Magic left.`))
	if terms["Minister of Magic"].Count != 2 {
		t.Fatalf("connector phrase = %+v", terms["Minister of Magic"])
	}
	if _, ok := terms["Aelric Storm-Blade"]; !ok {
		t.Fatalf("hyphenated multiword phrase missing: %+v", terms)
	}
}

func TestExtractVocabularyDeterministicAndMinCount(t *testing.T) {
	input := "Zathrian Zathrian Álfheim Álfheim Brightfall"
	a := ExtractVocabulary(input)
	b := ExtractVocabulary(input)
	if len(a) != len(b) {
		t.Fatalf("length mismatch")
	}
	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("not deterministic: %#v vs %#v", a, b)
		}
	}
	for i := 1; i < len(a); i++ {
		if a[i-1].Text > a[i].Text {
			t.Fatalf("not sorted: %#v", a)
		}
	}
	filtered := termMap(ExtractVocabularyWithOptions(VocabularyOptions{IncludeSingleCapitalized: true, MinCount: 2}, input))
	if _, ok := filtered["Brightfall"]; ok {
		t.Fatalf("MinCount did not filter one-off term")
	}
	if filtered["Zathrian"].Count != 2 || filtered["Álfheim"].Count != 2 {
		t.Fatalf("filtered terms wrong: %+v", filtered)
	}
}

func TestExtractBookVocabulary(t *testing.T) {
	book := parseTestEPUB(t, basicFiles())
	terms := termMap(ExtractBookVocabulary(book, DefaultVocabularyOptions()))
	if terms["Obsidian Gate"].Count != 2 {
		t.Fatalf("Obsidian Gate = %+v", terms["Obsidian Gate"])
	}
	if _, ok := terms["Reykjavík"]; !ok {
		t.Fatalf("Unicode term missing: %+v", terms)
	}
}
