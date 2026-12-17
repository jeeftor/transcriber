package config

import (
	"fmt"
	"path/filepath"
	"strings"
)

// PathMapping maps one Audiobookshelf server-local path prefix to the path
// where the same tree is visible to Transcriber.
type PathMapping struct {
	Server string `json:"server" yaml:"server"`
	Local  string `json:"local" yaml:"local"`
}

// ParsePathMappings parses comma-separated server=local mappings, for example:
// /data/audiobooks=/mnt/nas/audiobooks,/data/kids=/mnt/nas/kids
func ParsePathMappings(value string) ([]PathMapping, error) {
	entries := SplitCommaList(value)
	mappings := make([]PathMapping, 0, len(entries))
	for _, entry := range entries {
		parts := strings.SplitN(entry, "=", 2)
		if len(parts) != 2 {
			return nil, fmt.Errorf("path mapping %q must use server=local", entry)
		}
		server := filepath.Clean(strings.TrimSpace(parts[0]))
		local := filepath.Clean(strings.TrimSpace(parts[1]))
		if server == "." || local == "." || !filepath.IsAbs(server) || !filepath.IsAbs(local) {
			return nil, fmt.Errorf("path mapping %q requires absolute paths", entry)
		}
		mappings = append(mappings, PathMapping{Server: server, Local: local})
	}
	return mappings, nil
}

// ApplyPathMappings applies the longest matching server prefix. Prefixes must
// match a path boundary so /data/books2 is not rewritten by /data/books.
func ApplyPathMappings(path string, mappings []PathMapping) string {
	if path == "" {
		return ""
	}
	clean := filepath.Clean(path)
	bestLength := -1
	best := ""
	for _, mapping := range mappings {
		prefix := mapping.Server
		if clean != prefix && !strings.HasPrefix(clean, prefix+string(filepath.Separator)) {
			continue
		}
		if len(prefix) > bestLength {
			bestLength = len(prefix)
			best = filepath.Join(mapping.Local, strings.TrimPrefix(clean, prefix))
		}
	}
	if best != "" {
		return filepath.Clean(best)
	}
	return clean
}
