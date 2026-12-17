package transcribe

// Word is a single word timing when provided by whisper.cpp.
type Word struct {
	Start       float64 `json:"start"`
	End         float64 `json:"end"`
	Word        string  `json:"word"`
	Probability float64 `json:"probability,omitempty"`
}

// Segment is the subset of Whisper's verbose_json segment object used to
// merge transcripts and render subtitles. Extra response fields are retained
// in the per-part raw JSON files but do not need to be duplicated here.
type Segment struct {
	ID               int     `json:"id"`
	Start            float64 `json:"start"`
	End              float64 `json:"end"`
	Text             string  `json:"text"`
	AvgLogprob       float64 `json:"avg_logprob,omitempty"`
	NoSpeechProb     float64 `json:"no_speech_prob,omitempty"`
	CompressionRatio float64 `json:"compression_ratio,omitempty"`
	Words            []Word  `json:"words,omitempty"`
}

// Transcript is Lemonade/Whisper's verbose_json shape, normalized enough for
// combining multi-file audiobooks.
type Transcript struct {
	Model                       string             `json:"model,omitempty"`
	Task                        string             `json:"task,omitempty"`
	Language                    string             `json:"language,omitempty"`
	DetectedLanguage            string             `json:"detected_language,omitempty"`
	DetectedLanguageProbability float64            `json:"detected_language_probability,omitempty"`
	Duration                    float64            `json:"duration,omitempty"`
	Text                        string             `json:"text"`
	Segments                    []Segment          `json:"segments,omitempty"`
	LanguageProbabilities       map[string]float64 `json:"language_probabilities,omitempty"`
}
