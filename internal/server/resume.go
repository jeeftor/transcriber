package server

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/jeeftor/transcriber/internal/transcribe"
)

// formatAudioFingerprint renders the size+mtime identity used for part-artifact
// resume validation. Nanosecond precision matters: a replaced file within the
// same second must not validate.
func formatAudioFingerprint(fingerprint audioFingerprint) string {
	return fmt.Sprintf("%d:%d", fingerprint.Size, fingerprint.ModTime.UnixNano())
}

// tryReusePartArtifact loads a previously completed part transcript when its
// fingerprint sidecar matches the current source audio exactly. This is the
// multi-file resume contract layered above chunk-level resume: chunk artifacts
// recover partial files, part artifacts recover whole files, and a crash at
// any point in a multi-file book loses at most one in-flight chunk of work.
func (m *Manager) tryReusePartArtifact(id string, index int, before audioFingerprint) (transcribe.Transcript, []byte, bool) {
	jobDir := m.store.JobDir(id)
	fingerprintPath := filepath.Join(jobDir, "parts", fmt.Sprintf("%03d.fingerprint", index+1))
	recorded, err := os.ReadFile(fingerprintPath)
	if err != nil || string(recorded) != formatAudioFingerprint(before) {
		return transcribe.Transcript{}, nil, false
	}
	partPath := filepath.Join(jobDir, "parts", fmt.Sprintf("%03d.json", index+1))
	raw, err := os.ReadFile(partPath)
	if err != nil {
		return transcribe.Transcript{}, nil, false
	}
	var part transcribe.Transcript
	if err := json.Unmarshal(raw, &part); err != nil || len(part.Segments) == 0 {
		// Corrupt or empty artifacts must never validate — treat as absent and
		// re-transcribe. The bad files are overwritten by the fresh attempt.
		return transcribe.Transcript{}, nil, false
	}
	return part, raw, true
}
