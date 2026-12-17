package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadEnvFileDoesNotOverrideProcessEnvironment(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	content := `# comment
WHISPER_ENDPOINT=http://env-file:13305
WHISPER_MODEL="quoted model"
export ABS_LIBRARY_ROOTS=/books one,/books two # inline comment
SINGLE_QUOTED='literal # value'
INVALID-KEY=ignored-never-reached
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write env fixture: %v", err)
	}
	t.Setenv("WHISPER_ENDPOINT", "http://process-env:13305")
	if err := LoadEnvFile(path); err == nil {
		t.Fatal("expected invalid key error")
	}
	if got := os.Getenv("WHISPER_ENDPOINT"); got != "http://process-env:13305" {
		t.Fatalf("process env overridden: %q", got)
	}
}

func TestLoadEnvFileParsesCommonForms(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	content := `# comment
WHISPER_ENDPOINT=http://env-file:13305
WHISPER_MODEL="quoted model"
export ABS_LIBRARY_ROOTS=/books one,/books two # inline comment
SINGLE_QUOTED='literal # value'
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write env fixture: %v", err)
	}
	if err := LoadEnvFile(path); err != nil {
		t.Fatalf("LoadEnvFile: %v", err)
	}
	checks := map[string]string{
		"WHISPER_ENDPOINT":  "http://env-file:13305",
		"WHISPER_MODEL":     "quoted model",
		"ABS_LIBRARY_ROOTS": "/books one,/books two",
		"SINGLE_QUOTED":     "literal # value",
	}
	for key, want := range checks {
		if got := os.Getenv(key); got != want {
			t.Fatalf("%s = %q, want %q", key, got, want)
		}
	}
}

func TestLoadEnvFileMissingIsIgnored(t *testing.T) {
	if err := LoadEnvFile(filepath.Join(t.TempDir(), "missing.env")); err != nil {
		t.Fatalf("missing env file: %v", err)
	}
}
