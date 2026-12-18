package transcribe

import "testing"

func TestMergeChunksRebasesByNominalOffsets(t *testing.T) {
	parts := []ChunkPart{
		{Offset: 0, Transcript: Transcript{
			Model:    "test-model",
			Duration: 100, // backend-reported durations deliberately drifted
			Segments: []Segment{{Start: 10, End: 20, Text: "first"}},
		}},
		{Offset: 1191, Transcript: Transcript{
			Duration: 99.5,
			Segments: []Segment{{Start: 5, End: 15, Text: "second", Words: []Word{{Start: 5, End: 6, Word: "second"}}}},
		}},
		{Offset: 2406.75, Transcript: Transcript{
			Duration: 101,
			Segments: []Segment{{Start: 2, End: 4, Text: "third"}},
		}},
	}
	merged := MergeChunks(parts, 3600)
	if len(merged.Segments) != 3 {
		t.Fatalf("segments = %d, want 3", len(merged.Segments))
	}
	if merged.Segments[1].Start != 1196 || merged.Segments[1].End != 1206 {
		t.Errorf("second segment = %v..%v, want 1196..1206", merged.Segments[1].Start, merged.Segments[1].End)
	}
	if merged.Segments[1].Words[0].Start != 1196 {
		t.Errorf("second word start = %v, want 1196", merged.Segments[1].Words[0].Start)
	}
	if merged.Segments[2].Start != 2408.75 {
		t.Errorf("third segment start = %v, want 2408.75", merged.Segments[2].Start)
	}
	if merged.Duration != 3600 {
		t.Errorf("duration = %v, want probed 3600 regardless of backend durations", merged.Duration)
	}
	if merged.Model != "test-model" {
		t.Errorf("model = %q, want test-model", merged.Model)
	}
	for i, want := range []int{0, 1, 2} {
		if merged.Segments[i].ID != want {
			t.Errorf("segment %d id = %d", i, merged.Segments[i].ID)
		}
	}
}
