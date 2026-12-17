package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jeeftor/transcriber/internal/config"
)

func testSettingsServer(t *testing.T, environ map[string]string) (*httptest.Server, *config.Runtime) {
	t.Helper()
	if environ == nil {
		environ = map[string]string{}
	}
	runtime, err := config.Load(config.LoadOptions{
		ConfigPath:  filepath.Join(t.TempDir(), "config.yaml"),
		EnvFilePath: "none",
		Create:      true,
		Environ:     environ,
	})
	if err != nil {
		t.Fatalf("load settings: %v", err)
	}
	api := httptest.NewServer(NewServer(nil, nil, Config{Settings: runtime.Editor}).Routes())
	t.Cleanup(api.Close)
	return api, runtime
}

func TestSettingsAPIRedactsSecretsAndReportsFields(t *testing.T) {
	api, _ := testSettingsServer(t, map[string]string{"WHISPER_API_KEY": "<test-secret>"})
	resp, err := http.Get(api.URL + "/api/settings")
	if err != nil {
		t.Fatalf("get settings: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("settings status = %s", resp.Status)
	}
	var view config.SettingsView
	if err := json.NewDecoder(resp.Body).Decode(&view); err != nil {
		t.Fatalf("decode settings: %v", err)
	}
	secret := view.Fields["transcription.api_key"]
	if !secret.Set || secret.Value != nil || secret.Editable {
		t.Fatalf("secret mishandled: %+v", secret)
	}
	if view.Fields["transcription.model"].Value != "Whisper-Large-v3-Turbo" {
		t.Fatalf("model missing from view: %+v", view.Fields["transcription.model"])
	}
}

func TestSettingsAPIPatchAndLockedConflict(t *testing.T) {
	api, _ := testSettingsServer(t, nil)
	body := bytes.NewBufferString(`{"transcription":{"model":"patched-model"}}`)
	req, err := http.NewRequest(http.MethodPatch, api.URL+"/api/settings", body)
	if err != nil {
		t.Fatalf("new patch request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("patch settings: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("patch status = %s", resp.Status)
	}
	var view config.SettingsView
	if err := json.NewDecoder(resp.Body).Decode(&view); err != nil {
		t.Fatalf("decode patch response: %v", err)
	}
	if !view.RestartRequired || view.Fields["transcription.model"].Pending != "patched-model" {
		t.Fatalf("pending restart not reported: %+v", view.Fields["transcription.model"])
	}
}

func TestSettingsAPILockedConflict(t *testing.T) {
	api, _ := testSettingsServer(t, map[string]string{"WHISPER_MODEL": "env-model"})
	body := bytes.NewBufferString(`{"transcription":{"model":"blocked"}}`)
	req, err := http.NewRequest(http.MethodPatch, api.URL+"/api/settings", body)
	if err != nil {
		t.Fatalf("new patch request: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("patch settings: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("locked patch status = %s, want 409", resp.Status)
	}
	var errorBody map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&errorBody); err != nil {
		t.Fatalf("decode locked response: %v", err)
	}
	if !strings.Contains(errorBody["error"], "WHISPER_MODEL") {
		t.Fatalf("locked response should name override variable: %+v", errorBody)
	}
}
