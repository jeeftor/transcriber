package chapters

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// CueEntry is one parsed cue sheet track. Times in cue sheets are continuous
// positions in the concatenated audio program, which matches Transcriber's
// merged multi-file timeline semantics.
type CueEntry struct {
	Index int     `json:"index"`
	Title string  `json:"title"`
	Start float64 `json:"start"`
}

// ParseCue parses the TRACK/TITLE/INDEX subset of a cue sheet. It is
// deliberately lenient: real-world audiobook cue files are hand-ripped and
// frequently violate the strict frames range, use .cue.txt extensions, or
// omit fields. The FILE directive is ignored because audiobook cues often
// name a single rip file while the library holds split parts.
func ParseCue(data []byte) ([]CueEntry, error) {
	var entries []CueEntry
	var current *CueEntry
	flush := func() {
		if current != nil {
			entries = append(entries, *current)
			current = nil
		}
	}
	for lineNumber, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		upper := strings.ToUpper(line)
		switch {
		case strings.HasPrefix(upper, "TRACK "):
			flush()
			fields := strings.Fields(line)
			index := len(entries) + 1
			if len(fields) >= 2 {
				if parsed, err := strconv.Atoi(fields[1]); err == nil {
					index = parsed
				}
			}
			current = &CueEntry{Index: index}
		case strings.HasPrefix(upper, "TITLE ") && current != nil && current.Title == "":
			current.Title = unquote(strings.TrimSpace(line[len("TITLE "):]))
		case strings.HasPrefix(upper, "INDEX 01 ") && current != nil:
			timestamp := strings.TrimSpace(line[len("INDEX 01 "):])
			seconds, err := parseCueTime(timestamp)
			if err != nil {
				return nil, fmt.Errorf("cue line %d: %w", lineNumber+1, err)
			}
			current.Start = seconds
		}
	}
	flush()
	if len(entries) == 0 {
		return nil, fmt.Errorf("cue contains no tracks")
	}
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].Start < entries[j].Start })
	// Renumber after sorting: track numbers in hand-ripped cues are not
	// guaranteed to match playback order.
	for i := range entries {
		entries[i].Index = i + 1
	}
	return entries, nil
}

// parseCueTime parses mm:ss:ff cue timestamps. Frames are 1/75 second. The
// frames field is tolerated beyond the strict 0-74 range because hand-ripped
// audiobook cues frequently treat the third field as centiseconds or plain
// sub-second counters; the error is at most half a second and these cues are
// review-oriented evidence, not frame-exact cutting data.
func parseCueTime(value string) (float64, error) {
	parts := strings.Split(strings.TrimSpace(value), ":")
	if len(parts) != 3 {
		return 0, fmt.Errorf("invalid cue timestamp %q", value)
	}
	minutes, err := strconv.Atoi(parts[0])
	if err != nil {
		return 0, fmt.Errorf("invalid cue minutes in %q", value)
	}
	seconds, err := strconv.Atoi(parts[1])
	if err != nil {
		return 0, fmt.Errorf("invalid cue seconds in %q", value)
	}
	frames, err := strconv.Atoi(parts[2])
	if err != nil {
		return 0, fmt.Errorf("invalid cue frames in %q", value)
	}
	return float64(minutes*60+seconds) + float64(frames)/75.0, nil
}

func unquote(value string) string {
	if len(value) >= 2 && strings.HasPrefix(value, "\"") && strings.HasSuffix(value, "\"") {
		return value[1 : len(value)-1]
	}
	return value
}

// FromCue converts cue entries to candidates with exact-boundary evidence.
// End times chain like heuristic candidates; duration bounds the final entry.
func FromCue(entries []CueEntry, duration float64) []Candidate {
	candidates := make([]Candidate, 0, len(entries))
	for i, entry := range entries {
		end := duration
		if i+1 < len(entries) {
			end = entries[i+1].Start
		}
		title := entry.Title
		if title == "" {
			title = fmt.Sprintf("Track %d", entry.Index)
		}
		candidates = append(candidates, Candidate{
			Index:      i + 1,
			Title:      title,
			Start:      entry.Start,
			End:        end,
			Marker:     "cue",
			Confidence: 0.95,
			Evidence:   []string{"cue sheet track " + strconv.Itoa(entry.Index)},
		})
	}
	return candidates
}
