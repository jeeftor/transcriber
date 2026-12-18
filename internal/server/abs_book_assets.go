package server

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"time"
)

type absEPUBMatch struct {
	ItemID  string `json:"item_id"`
	Title   string `json:"title"`
	Author  string `json:"author,omitempty"`
	Library string `json:"library"`
}

func (s *Server) handleABSEPUBMatch(w http.ResponseWriter, r *http.Request) {
	if !s.requireABS(w) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	result, err := s.findABSEPUBMatch(ctx, r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadGateway, errors.New("Audiobookshelf EPUB search failed"))
		return
	}
	writeJSON(w, http.StatusOK, result)
}

type absEPUBSearchResult struct {
	Status string        `json:"status"`
	Match  *absEPUBMatch `json:"match,omitempty"`
}

func (s *Server) findABSEPUBMatch(ctx context.Context, itemID string) (absEPUBSearchResult, error) {
	result := absEPUBSearchResult{Status: "not_found"}
	client := s.config.ABSClient
	audio, err := client.Item(ctx, itemID)
	if err != nil {
		return result, err
	}
	metadata := audio.Media.Metadata
	query := strings.TrimSpace(metadata.Title)
	if query == "" {
		return result, nil
	}
	libraries, err := client.Libraries(ctx)
	if err != nil {
		return result, err
	}
	var bestScore float64
	for _, library := range libraries {
		if library.MediaType != "book" || library.ID == audio.LibraryID {
			continue
		}
		items, err := client.SearchLibrary(ctx, library.ID, query)
		if err != nil {
			return result, err
		}
		for _, item := range items {
			file := item.Media.EbookFile
			if item.ID == "" || item.ID == audio.ID || item.IsMissing || item.IsInvalid ||
				len(item.Media.AudioFiles) > 0 || item.Media.NumAudioFiles > 0 ||
				file == nil || !strings.EqualFold(filepath.Ext(file.Metadata.Filename), ".epub") {
				continue
			}
			ebook := item.Media.Metadata
			score := MatchConfidence(metadata.Title, metadata.AuthorName, ebook.Title, ebook.AuthorName)
			// Require stronger evidence than the inventory's pairing threshold.
			// An exact title with a conflicting author scores 0.65.
			if score < minimumEbookMatchConfidence {
				continue
			}
			switch {
			case score > bestScore:
				bestScore = score
				result.Status = "matched"
				result.Match = &absEPUBMatch{ItemID: item.ID, Title: ebook.Title, Author: ebook.AuthorName, Library: library.Name}
			case score == bestScore && result.Match != nil && item.ID != result.Match.ItemID:
				result.Status = "ambiguous"
				result.Match = nil
			}
		}
	}
	return result, nil
}

func (s *Server) handleABSCover(w http.ResponseWriter, r *http.Request) {
	if !s.requireABS(w) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	body, err := s.config.ABSClient.Cover(ctx, r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadGateway, errors.New("Audiobookshelf cover unavailable"))
		return
	}
	defer body.Close()
	reader := bufio.NewReader(body)
	prefix, _ := reader.Peek(512)
	contentType := http.DetectContentType(prefix)
	switch contentType {
	case "image/jpeg", "image/png", "image/webp", "image/gif":
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = io.Copy(w, reader)
	default:
		writeError(w, http.StatusBadGateway, errors.New("Audiobookshelf did not return a cover image"))
	}
}
