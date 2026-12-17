package config

import "strings"

// SplitCommaList parses comma-separated environment configuration while
// trimming whitespace and dropping empty entries.
func SplitCommaList(value string) []string {
	parts := strings.Split(value, ",")
	result := make([]string, 0, len(parts))
	for _, part := range parts {
		if part = strings.TrimSpace(part); part != "" {
			result = append(result, part)
		}
	}
	return result
}
