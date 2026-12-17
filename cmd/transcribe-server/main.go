package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"transcribe/internal/abs"
	"transcribe/internal/config"
	"transcribe/internal/server"
)

func main() {
	envFile := env("TRANSCRIBE_ENV_FILE", ".env")
	if err := config.LoadEnvFile(envFile); err != nil {
		log.Fatalf("load environment file: %v", err)
	}

	listenAddr := env("LISTEN_ADDR", ":8087")
	dataDir := env("DATA_DIR", "./data")
	backendURLList := firstEnv("WHISPER_ENDPOINTS", "LEMONADE_URLS")
	backendURL := firstEnv("WHISPER_ENDPOINT", "LEMONADE_URL")
	if backendURL == "" {
		backendURL = "http://localhost:13305"
	}
	backendURLs := server.ParseBackendURLs(backendURLList, backendURL)
	model := firstEnv("WHISPER_MODEL", "LEMONADE_TRANSCRIBE_MODEL")
	if model == "" {
		model = "Whisper-Large-v3-Turbo"
	}
	apiKey := firstEnv("WHISPER_API_KEY", "LEMONADE_API_KEY")
	workers := intEnv("TRANSCRIBE_WORKERS", 1)
	uploadMaxBytes := int64Env("UPLOAD_MAX_BYTES", 8<<30)
	transcriptionTimeout := durationEnv("TRANSCRIPTION_TIMEOUT", 8*time.Hour)
	wordVTT := boolEnv("VTT_WORD_TIMESTAMPS", true)
	absServer := firstEnv("ABS_SERVER", "AUDIOBOOKSHELF_URL")
	absAPIKey := firstEnv("ABS_API_KEY", "AUDIOBOOKSHELF_API_KEY")
	absLibraryRoots := config.SplitCommaList(os.Getenv("ABS_LIBRARY_ROOTS"))
	absPathMappings, err := config.ParsePathMappings(os.Getenv("ABS_PATH_MAP"))
	if err != nil {
		log.Fatalf("parse ABS_PATH_MAP: %v", err)
	}

	var absClient *abs.Client
	if absServer != "" {
		absClient, err = abs.NewClient(absServer, absAPIKey)
		if err != nil {
			log.Fatalf("configure Audiobookshelf client: %v", err)
		}
	}

	store, err := server.OpenStore(dataDir)
	if err != nil {
		log.Fatalf("open job store: %v", err)
	}
	backends, err := server.NewBackends(backendURLs, model, apiKey)
	if err != nil {
		log.Fatalf("configure transcription backends: %v", err)
	}
	manager := server.NewManager(store, backends, workers, transcriptionTimeout, wordVTT)
	manager.SetABSClient(absClient)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	manager.Start(ctx)

	api := server.NewServer(manager, backends, server.Config{
		DefaultModel:       model,
		UploadMaxBytes:     uploadMaxBytes,
		AllowedExtensions:  []string{".mp3", ".m4a", ".m4b", ".wav", ".flac", ".ogg", ".opus", ".aac", ".wma", ".mp4"},
		LemonadeConfigured: len(backendURLs) > 0,
		ABSClient:          absClient,
		ABSLibraryRoots:    absLibraryRoots,
		ABSPathMappings:    absPathMappings,
	})
	httpServer := &http.Server{
		Addr:              listenAddr,
		Handler:           api.Routes(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Printf("transcribe-server listening on %s", listenAddr)
		log.Printf("whisper transcription backends: %v (model %s)", backendURLs, model)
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

func firstEnv(keys ...string) string {
	for _, key := range keys {
		if value := os.Getenv(key); value != "" {
			return value
		}
	}
	return ""
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func intEnv(key string, fallback int) int {
	value, err := strconv.Atoi(os.Getenv(key))
	if err != nil || value < 1 {
		return fallback
	}
	return value
}

func int64Env(key string, fallback int64) int64 {
	value, err := strconv.ParseInt(os.Getenv(key), 10, 64)
	if err != nil || value < 1 {
		return fallback
	}
	return value
}

func durationEnv(key string, fallback time.Duration) time.Duration {
	value, err := time.ParseDuration(os.Getenv(key))
	if err != nil || value <= 0 {
		return fallback
	}
	return value
}

func boolEnv(key string, fallback bool) bool {
	value := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	if value == "" {
		return fallback
	}
	return value == "1" || value == "true" || value == "yes" || value == "on"
}
