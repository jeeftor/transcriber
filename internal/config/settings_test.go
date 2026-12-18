package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func loadTestRuntime(t *testing.T, yamlText, dotenvText string, environ map[string]string) (*Runtime, string) {
	t.Helper()
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.yaml")
	if yamlText != "" {
		if err := os.WriteFile(configPath, []byte(yamlText), 0o600); err != nil {
			t.Fatalf("write config: %v", err)
		}
	}
	envPath := filepath.Join(dir, ".env")
	if dotenvText != "" {
		if err := os.WriteFile(envPath, []byte(dotenvText), 0o600); err != nil {
			t.Fatalf("write dotenv: %v", err)
		}
	}
	if environ == nil {
		environ = map[string]string{}
	}
	runtime, err := Load(LoadOptions{ConfigPath: configPath, EnvFilePath: envPath, Create: true, Environ: environ})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return runtime, configPath
}

func TestLoadPrecedenceDefaultsFileDotenvEnvironment(t *testing.T) {
	yamlText := `server:
  workers: 3
transcription:
  endpoints:
    - http://file-backend:13305
  model: file-model
audiobookshelf:
  server: http://file-abs:13378
`
	dotenvText := `WHISPER_MODEL=dotenv-model
TRANSCRIBER_WORKERS=4
ABS_SERVER=http://dotenv-abs:13378
`
	runtime, _ := loadTestRuntime(t, yamlText, dotenvText, map[string]string{
		"WHISPER_MODEL": "env-model",
	})
	values := runtime.Values
	if values.Transcription.Model != "env-model" {
		t.Fatalf("model = %q, want process env winner", values.Transcription.Model)
	}
	if values.Server.Workers != 4 {
		t.Fatalf("workers = %d, want dotenv winner over file", values.Server.Workers)
	}
	if got := values.Transcription.Endpoints[0]; got != "http://file-backend:13305" {
		t.Fatalf("endpoint = %q, want YAML winner over default", got)
	}
	if values.Audiobookshelf.Server != "http://dotenv-abs:13378" {
		t.Fatalf("ABS server = %q, want dotenv winner", values.Audiobookshelf.Server)
	}
	if runtime.Sources["transcription.model"] != "env" || runtime.Sources["server.workers"] != "dotenv" || runtime.Sources["transcription.endpoints"] != "file" {
		t.Fatalf("unexpected sources: %+v", runtime.Sources)
	}
}

func TestLoadCreatesOwnerOnlyConfig(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.yaml")
	_, err := Load(LoadOptions{ConfigPath: configPath, EnvFilePath: "none", Create: true, Environ: map[string]string{}})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	info, err := os.Stat(configPath)
	if err != nil {
		t.Fatalf("stat created config: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("created config mode = %o, want 600", info.Mode().Perm())
	}
}

func TestSettingsViewRedactsSecretsAndReportsSources(t *testing.T) {
	yamlText := `transcription:
  api_key: "<test-secret>"
audiobookshelf:
  api_key: "<test-secret>"
`
	runtime, _ := loadTestRuntime(t, yamlText, "", map[string]string{"WHISPER_MODEL": "env-model"})
	view, err := runtime.Editor.View()
	if err != nil {
		t.Fatalf("View: %v", err)
	}
	secret := view.Fields["transcription.api_key"]
	if !secret.Set || secret.Value != nil {
		t.Fatalf("secret leaked or not marked set: %+v", secret)
	}
	model := view.Fields["transcription.model"]
	if model.Editable || model.Source != "env" || model.EnvVar != "WHISPER_MODEL" || !strings.Contains(model.Reason, "WHISPER_MODEL") {
		t.Fatalf("env override not locked with exact variable: %+v", model)
	}
}

func TestSettingsPatchWritesYamlAndReportsPendingRestart(t *testing.T) {
	runtime, configPath := loadTestRuntime(t, "", "", nil)
	view, err := runtime.Editor.Patch(map[string]any{
		"transcription": map[string]any{"model": "patched-model"},
		"audiobookshelf": map[string]any{
			"library_roots": []any{"/books", "/kids"},
			"path_mappings": []any{map[string]any{"server": "/data/audiobooks", "local": "/books"}},
		},
	})
	if err != nil {
		t.Fatalf("Patch: %v", err)
	}
	if !view.RestartRequired {
		t.Fatalf("patch did not report restart requirement: %+v", view)
	}
	field := view.Fields["transcription.model"]
	if field.Pending != "patched-model" || field.Value != "Whisper-Large-v3-Turbo" {
		t.Fatalf("active/pending mismatch: %+v", field)
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("read patched config: %v", err)
	}
	text := string(data)
	for _, want := range []string{"patched-model", "/books", "/data/audiobooks"} {
		if !strings.Contains(text, want) {
			t.Fatalf("patched config missing %q:\n%s", want, text)
		}
	}
}

func TestSettingsPatchRejectsLockedAndUnknownFields(t *testing.T) {
	runtime, _ := loadTestRuntime(t, "", "", map[string]string{"WHISPER_MODEL": "env-model"})
	if _, err := runtime.Editor.Patch(map[string]any{"transcription": map[string]any{"model": "blocked"}}); !errors.Is(err, ErrLocked) {
		t.Fatalf("locked patch error = %v, want ErrLocked", err)
	}
	if _, err := runtime.Editor.Patch(map[string]any{"bogus": map[string]any{"value": true}}); err == nil || !strings.Contains(err.Error(), "unknown setting") {
		t.Fatalf("unknown patch error = %v", err)
	}
}

func TestSecretFileEnvironmentWinsAndIsReported(t *testing.T) {
	dir := t.TempDir()
	secretPath := filepath.Join(dir, "secret")
	if err := os.WriteFile(secretPath, []byte(" <test-secret>\n"), 0o600); err != nil {
		t.Fatalf("write secret: %v", err)
	}
	runtime, _ := loadTestRuntime(t, "", "", map[string]string{
		"WHISPER_API_KEY":      "<direct-test-secret>",
		"WHISPER_API_KEY_FILE": secretPath,
	})
	if runtime.Values.Transcription.APIKey != "<test-secret>" {
		t.Fatalf("secret file did not win: %q", runtime.Values.Transcription.APIKey)
	}
	view, err := runtime.Editor.View()
	if err != nil {
		t.Fatalf("View: %v", err)
	}
	field := view.Fields["transcription.api_key"]
	if field.Source != "env-file" || field.Value != nil || !field.Set || field.Editable {
		t.Fatalf("unexpected secret file field: %+v", field)
	}
}

func TestValidationRejectsBadMergedConfiguration(t *testing.T) {
	yamlText := `server:
  workers: 0
`
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte(yamlText), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	_, err := Load(LoadOptions{ConfigPath: path, EnvFilePath: "none", Environ: map[string]string{}})
	if err == nil || !strings.Contains(err.Error(), "workers") {
		t.Fatalf("expected workers validation error, got %v", err)
	}
}

func TestFreshCreatedConfigDoesNotRequireRestart(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.yaml")
	runtime, err := Load(LoadOptions{ConfigPath: configPath, EnvFilePath: "none", Create: true, Environ: map[string]string{}})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	view, err := runtime.Editor.View()
	if err != nil {
		t.Fatalf("View: %v", err)
	}
	if view.RestartRequired {
		t.Fatalf("fresh created config unexpectedly requires restart: %+v", view)
	}
}

// TestEveryRegisteredFieldRoundTrips is the regression test for the
// automation-settings bug: fieldDefs entries existed for automation/retention
// but the hand-written accessors silently lacked them, making those settings
// unconfigurable at runtime. Every registered path must resolve for both read
// and write, or the settings UI and env layering lie to the operator.
func TestEveryRegisteredFieldRoundTrips(t *testing.T) {
	for _, def := range fieldDefs {
		cfg, err := defaultFileConfig()
		if err != nil {
			t.Fatalf("defaults: %v", err)
		}
		if got := fieldValue(&cfg, def.Path); got == nil {
			t.Errorf("%s: fieldValue returned nil for registered setting", def.Path)
		}
		probe := probeValueForType(t, def)
		if err := setFieldValue(&cfg, def.Path, probe); err != nil {
			t.Errorf("%s: setFieldValue failed for registered setting: %v", def.Path, err)
			continue
		}
		// Numeric conversions are legitimate (int64 probe into int field);
		// compare through formatting rather than exact type identity.
		if got := fieldValue(&cfg, def.Path); fmt.Sprintf("%v", got) != fmt.Sprintf("%v", probe) {
			t.Errorf("%s: round trip mismatch: wrote %#v read %#v", def.Path, probe, got)
		}
	}
}

func probeValueForType(t *testing.T, def fieldDef) any {
	t.Helper()
	switch def.Type {
	case "bool":
		return true
	case "int", "int64", "bytes":
		return int64(3)
	case "duration", "string", "secret":
		return "probe"
	case "strings", "stringList", "string-list":
		return []string{"probe"}
	case "path-mappings", "pathMappings":
		return []PathMapping{{Server: "a", Local: "b"}}
	default:
		t.Fatalf("unknown field type %q for %s — extend probeValueForType", def.Type, def.Path)
		return nil
	}
}
