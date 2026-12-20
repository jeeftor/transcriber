package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jeeftor/transcriber/internal/abs"
	"github.com/jeeftor/transcriber/internal/buildinfo"
	"github.com/jeeftor/transcriber/internal/config"
	"github.com/jeeftor/transcriber/internal/media"
	"github.com/jeeftor/transcriber/internal/server"
)

func runHealthcheck() int {
	url := os.Getenv("TRANSCRIBER_HEALTHCHECK_URL")
	if url == "" {
		url = "http://127.0.0.1:8087/healthz"
	}
	client := &http.Client{Timeout: 3 * time.Second}
	response, err := client.Get(url)
	if err != nil {
		fmt.Fprintf(os.Stderr, "healthcheck failed: %v\n", err)
		return 1
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode > 299 {
		fmt.Fprintf(os.Stderr, "healthcheck status: %s\n", response.Status)
		return 1
	}
	return 0
}

func redactedEndpoints(endpoints []string) []string {
	redacted := make([]string, 0, len(endpoints))
	for _, endpoint := range endpoints {
		parsed, err := url.Parse(endpoint)
		if err != nil {
			redacted = append(redacted, "<invalid-url>")
			continue
		}
		parsed.User = nil
		redacted = append(redacted, parsed.String())
	}
	return redacted
}

func printVersion() {
	if data, err := json.Marshal(buildinfo.Current()); err == nil {
		fmt.Printf("transcriber-server %s\n", data)
		return
	}
	info := buildinfo.Current()
	fmt.Printf("transcriber-server %s commit %s built %s\n", info.Version, info.Commit, info.Date)
}

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "healthcheck":
			os.Exit(runHealthcheck())
		case "version":
			printVersion()
			return
		default:
			fmt.Fprintf(os.Stderr, "usage: transcriber-server [healthcheck|version]\n")
			os.Exit(2)
		}
	}

	settings, err := config.Load(config.LoadOptions{Create: true})
	if err != nil {
		log.Fatalf("load configuration: %v", err)
	}
	cfg := settings.Values

	transcriptionTimeout, err := time.ParseDuration(cfg.Server.TranscriptionTimeout)
	if err != nil {
		log.Fatalf("parse transcription timeout: %v", err)
	}

	var absClient *abs.Client
	if cfg.Audiobookshelf.Server != "" {
		absClient, err = abs.NewClient(cfg.Audiobookshelf.Server, cfg.Audiobookshelf.APIKey)
		if err != nil {
			log.Fatalf("configure Audiobookshelf client: %v", err)
		}
	}

	store, err := server.OpenStore(cfg.Server.DataDir)
	if err != nil {
		log.Fatalf("open job store: %v", err)
	}
	backends, err := server.NewBackends(cfg.Transcription.Endpoints, cfg.Transcription.Model, cfg.Transcription.APIKey)
	if err != nil {
		log.Fatalf("configure transcription backends: %v", err)
	}
	manager := server.NewManager(store, backends, cfg.Server.Workers, transcriptionTimeout, cfg.Transcription.VTTWordTimestamps)
	if cfg.Transcription.BackendMaxConcurrent > 0 {
		manager.SetBackendPool(server.NewBackendPool(backends, cfg.Transcription.BackendMaxConcurrent))
	}
	manager.SetABSClient(absClient)
	manager.SetEbookResolver(func(serverPath string) string {
		return server.ResolveDirectPath(serverPath, cfg.Audiobookshelf.LibraryRoots, cfg.Audiobookshelf.PathMappings)
	})

	chunkTarget, err := time.ParseDuration(cfg.Transcription.ChunkTargetDuration)
	if err != nil {
		log.Fatalf("parse chunk target duration: %v", err)
	}
	chunkMin, err := time.ParseDuration(cfg.Transcription.ChunkMinFileDuration)
	if err != nil {
		log.Fatalf("parse chunk minimum file duration: %v", err)
	}
	chunking := server.ChunkingConfig{Enabled: cfg.Transcription.ChunkingEnabled, Target: chunkTarget, MinFileLength: chunkMin, Concurrency: cfg.Transcription.ChunkConcurrency}
	if cfg.Transcription.ChunkingEnabled {
		tools, err := media.FindTools(cfg.Transcription.FFmpegPath)
		if err != nil {
			log.Printf("chunking degraded: %v; long files will transcribe whole", err)
		} else {
			chunking.Tools = tools
			log.Printf("silence-aware chunking enabled: target %s, minimum file %s", chunkTarget, chunkMin)
		}
	}
	manager.SetChunking(chunking)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	manager.Start(ctx)
	manager.BackendPool().StartProbing(ctx, 30*time.Second)

	apiScanInterval, _ := time.ParseDuration(cfg.Automation.ScanInterval)
	api := server.NewServer(manager, backends, server.Config{
		DefaultModel:       cfg.Transcription.Model,
		UploadMaxBytes:     cfg.Server.UploadMaxBytes,
		AllowedExtensions:  []string{".mp3", ".m4a", ".m4b", ".wav", ".flac", ".ogg", ".opus", ".aac", ".wma", ".mp4"},
		LemonadeConfigured: len(cfg.Transcription.Endpoints) > 0,
		ABSClient:          absClient,
		ABSLibraryRoots:    cfg.Audiobookshelf.LibraryRoots,
		ABSPathMappings:    cfg.Audiobookshelf.PathMappings,
		Settings:           settings.Editor,
		ScanInterval:       apiScanInterval,
	})
	httpServer := &http.Server{
		Addr:              cfg.Server.Listen,
		Handler:           api.Routes(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	// The scan scheduler runs whenever Audiobookshelf is configured, even with
	// automation disabled: scanning is read-only and keeps inventory and
	// chapter-hygiene snapshots fresh. Only job creation is opt-in.
	if absClient != nil {
		scanInterval, err := time.ParseDuration(cfg.Automation.ScanInterval)
		if err != nil {
			log.Fatalf("parse automation scan interval: %v", err)
		}
		cooldown, err := time.ParseDuration(cfg.Automation.FailureCooldown)
		if err != nil {
			log.Fatalf("parse automation failure cooldown: %v", err)
		}
		scheduler := server.NewScheduler(api, server.AutomationConfig{
			Enabled:           cfg.Automation.Enabled,
			ScanInterval:      scanInterval,
			MaxConcurrentJobs: cfg.Automation.MaxConcurrentJobs,
			MaxJobsPerHour:    cfg.Automation.MaxJobsPerHour,
			MaxAttempts:       cfg.Automation.MaxAttempts,
			FailureCooldown:   cooldown,
			AutoPublish:       cfg.Automation.AutoPublish,
		})
		go scheduler.Start(ctx)
	}
	api.StartRetention(cfg.Retention.InputKeepDays, cfg.Retention.ChunkKeepDays, cfg.Retention.ChapterBackupKeep)

	errCh := make(chan error, 1)
	go func() {
		log.Printf("VERSION %s | Starting transcriber-server commit=%s built=%s", buildinfo.Version, buildinfo.Commit, buildinfo.Date)
		log.Printf("transcriber-server listening on %s", cfg.Server.Listen)
		log.Printf("whisper transcription backends: %v (model %s)", redactedEndpoints(cfg.Transcription.Endpoints), cfg.Transcription.Model)
		errCh <- httpServer.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
		log.Printf("shutdown requested")
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("server failed: %v", err)
		}
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		log.Printf("http shutdown: %v", err)
	}
	manager.Wait()
}
