package textalign

import "testing"

func TestTokensPreserveUnicodeLetters(t *testing.T) {
	got := Tokens("Guðvarr, Elena-Lúcifer! don't stop")
	want := []string{"guðvarr", "elena", "lúcifer", "don't", "stop"}
	if len(got) != len(want) {
		t.Fatalf("Tokens = %#v, want %#v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("Tokens = %#v, want %#v", got, want)
		}
	}
}

func TestWordErrorRate(t *testing.T) {
	if got := WordErrorRate("hello there world", "hello there world"); got != 0 {
		t.Fatalf("identical WER = %v", got)
	}
	if got := WordErrorRate("hello there world", "hello world"); got != 1.0/3.0 {
		t.Fatalf("deletion WER = %v", got)
	}
	if got := WordErrorRate("", "hello"); got != 1 {
		t.Fatalf("empty reference WER = %v", got)
	}
}

func TestLevenshteinTokens(t *testing.T) {
	if got := LevenshteinTokens([]string{"a", "b", "c"}, []string{"a", "x", "c", "d"}); got != 2 {
		t.Fatalf("distance = %d, want 2", got)
	}
}
