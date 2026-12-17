package server

import "testing"

func TestParseBackendURLs(t *testing.T) {
	got := ParseBackendURLs(" http://one:13305,http://two:13305,, ", "http://fallback:13305")
	if len(got) != 2 || got[0] != "http://one:13305" || got[1] != "http://two:13305" {
		t.Fatalf("ParseBackendURLs = %#v", got)
	}
}

func TestParseBackendURLsFallback(t *testing.T) {
	got := ParseBackendURLs("", "http://fallback:13305")
	if len(got) != 1 || got[0] != "http://fallback:13305" {
		t.Fatalf("ParseBackendURLs fallback = %#v", got)
	}
}

func TestNewBackendsDeduplicatesAndRequiresURLs(t *testing.T) {
	backends, err := NewBackends([]string{"http://one:13305/", "http://one:13305", "http://two:13305"}, "model", "")
	if err != nil {
		t.Fatalf("NewBackends: %v", err)
	}
	if len(backends) != 2 {
		t.Fatalf("unexpected backend count: %d", len(backends))
	}
	if backends[0].Name != "Lemonade one:13305" {
		t.Fatalf("backend name = %q", backends[0].Name)
	}
	if _, err := NewBackends(nil, "model", ""); err == nil {
		t.Fatal("expected error for no backend URLs")
	}
}

func TestSelectBackendRoundRobin(t *testing.T) {
	backends, err := NewBackends([]string{"http://one:13305", "http://two:13305"}, "model", "")
	if err != nil {
		t.Fatalf("NewBackends: %v", err)
	}
	manager := NewManager(nil, backends, 1, 0, true)
	for i := 0; i < 4; i++ {
		want := backends[i%2].ID
		if got := manager.selectBackend().ID; got != want {
			t.Fatalf("selection %d = %s, want %s", i, got, want)
		}
	}
}
