package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jeeftor/transcriber/internal/buildinfo"
)

func TestVersionAndLivenessEndpoints(t *testing.T) {
	api := httptest.NewServer(NewServer(nil, nil, Config{}).Routes())
	defer api.Close()

	response, err := http.Get(api.URL + "/api/version")
	if err != nil {
		t.Fatalf("get version: %v", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("version status = %s", response.Status)
	}
	var info buildinfo.Info
	if err := json.NewDecoder(response.Body).Decode(&info); err != nil {
		t.Fatalf("decode version: %v", err)
	}
	if info.Version == "" || info.Commit == "" || info.Date == "" {
		t.Fatalf("incomplete build info: %+v", info)
	}

	response, err = http.Get(api.URL + "/healthz")
	if err != nil {
		t.Fatalf("get liveness: %v", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("liveness status = %s", response.Status)
	}
}
