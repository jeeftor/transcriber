package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/jeeftor/transcriber/internal/benchmark"
	"github.com/jeeftor/transcriber/internal/config"
	"github.com/jeeftor/transcriber/internal/lemonade"
	"github.com/jeeftor/transcriber/internal/textalign"
)

func main() {
	_ = config.LoadEnvFile(env("TRANSCRIBER_ENV_FILE", ".env"))
	backendDefault := firstEnv("WHISPER_ENDPOINT", "LEMONADE_URL")
	if backendDefault == "" {
		backendDefault = "http://localhost:13305"
	}
	backendURL := flag.String("backend", backendDefault, "OpenAI-compatible transcription backend URL")
	modelDefault := firstEnv("WHISPER_MODEL", "LEMONADE_TRANSCRIBE_MODEL")
	if modelDefault == "" {
		modelDefault = "Whisper-Large-v3-Turbo"
	}
	model := flag.String("model", modelDefault, "backend transcription model")
	apiKey := flag.String("api-key", "", "optional bearer token (default from WHISPER_API_KEY/LEMONADE_API_KEY)")
	audioPath := flag.String("audio", "", "audio fixture path (required)")
	repeats := flag.Int("repeat", 3, "number of sequential benchmark runs")
	timeout := flag.Duration("timeout", 30*time.Minute, "timeout per run")
	jsonOutput := flag.String("json", "", "optional JSON output path")
	markdownOutput := flag.String("markdown", "", "optional Markdown output path")
	referencePath := flag.String("reference", "", "optional reference transcript text for word-error-rate measurement")
	flag.Parse()

	if *apiKey == "" {
		*apiKey = firstEnv("WHISPER_API_KEY", "LEMONADE_API_KEY")
	}
	if *audioPath == "" {
		log.Fatal("-audio is required")
	}
	if *repeats < 1 {
		log.Fatal("-repeat must be at least 1")
	}
	stat, err := os.Stat(*audioPath)
	if err != nil {
		log.Fatalf("stat audio fixture: %v", err)
	}

	referenceText := ""
	if *referencePath != "" {
		data, err := os.ReadFile(*referencePath)
		if err != nil {
			log.Fatalf("read reference transcript: %v", err)
		}
		referenceText = string(data)
	}

	client := lemonade.NewClient(*backendURL, *model, *apiKey)
	samples := make([]benchmark.Sample, 0, *repeats)
	for run := 1; run <= *repeats; run++ {
		ctx, cancel := context.WithTimeout(context.Background(), *timeout)
		started := time.Now()
		transcript, _, err := client.TranscribeFile(ctx, *audioPath, stat.Name(), *model)
		wall := time.Since(started)
		cancel()
		sample := benchmark.Sample{
			Run:             run,
			Backend:         *backendURL,
			Model:           *model,
			AudioPath:       *audioPath,
			AudioBytes:      stat.Size(),
			WallTime:        wall,
			WallTimeSeconds: benchmark.RoundFloat(wall.Seconds(), 3),
		}
		if err != nil {
			sample.Error = err.Error()
		} else {
			sample.Success = true
			sample.AudioDuration = transcript.Duration
			sample.TranscriptChars = len(transcript.Text)
			sample.TranscriptSegments = len(transcript.Segments)
			if referenceText != "" {
				sample.WordErrorRate = benchmark.RoundFloat(textalign.WordErrorRate(referenceText, transcript.Text), 4)
				sample.WordErrorMeasured = true
			}
			if transcript.Duration > 0 {
				sample.RealtimeFactor = benchmark.RoundFloat(transcript.Duration/wall.Seconds(), 3)
			}
		}
		samples = append(samples, sample)
		fmt.Fprintf(os.Stderr, "run %d/%d: success=%v wall=%s realtime=%.2fx\n", run, *repeats, sample.Success, wall, sample.RealtimeFactor)
	}

	summary := benchmark.Aggregate(samples)
	report := map[string]any{"summary": summary, "samples": samples}
	encoded, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		log.Fatalf("encode report: %v", err)
	}
	if *jsonOutput == "" || *jsonOutput == "-" {
		fmt.Println(string(encoded))
	} else if err := os.WriteFile(*jsonOutput, append(encoded, '\n'), 0o644); err != nil {
		log.Fatalf("write JSON report: %v", err)
	}
	if *markdownOutput != "" {
		file, err := os.Create(*markdownOutput)
		if err != nil {
			log.Fatalf("create Markdown report: %v", err)
		}
		if err := benchmark.WriteMarkdown(file, samples, summary); err != nil {
			_ = file.Close()
			log.Fatalf("write Markdown report: %v", err)
		}
		if err := file.Close(); err != nil {
			log.Fatalf("close Markdown report: %v", err)
		}
	}
	if summary.Successes == 0 {
		os.Exit(1)
	}
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func firstEnv(keys ...string) string {
	for _, key := range keys {
		if value := os.Getenv(key); value != "" {
			return value
		}
	}
	return ""
}
