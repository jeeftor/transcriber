package server

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/jeeftor/transcriber/internal/abs"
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

func (s *Server) handleConfirmABSEPUB(w http.ResponseWriter, r *http.Request) {
	if !s.requireABS(w) {
		return
	}
	if s.manager == nil {
		writeError(w, http.StatusServiceUnavailable, errors.New("job store is unavailable"))
		return
	}
	var request struct {
		EbookItemID string `json:"ebook_item_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&request); err != nil || strings.TrimSpace(request.EbookItemID) == "" {
		writeError(w, http.StatusBadRequest, errors.New("an EPUB item ID is required"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	client := s.config.ABSClient
	audio, err := client.Item(ctx, r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadGateway, errors.New("Audiobookshelf could not load the audiobook"))
		return
	}
	ebook, err := client.Item(ctx, request.EbookItemID)
	if err != nil {
		writeError(w, http.StatusBadGateway, errors.New("Audiobookshelf could not load the EPUB"))
		return
	}
	file := itemEPUB(ebook)
	if audio.ID == "" || len(audio.Media.AudioFiles) == 0 || audio.IsInvalid || audio.IsMissing ||
		ebook.ID == "" || file == nil || len(ebook.Media.AudioFiles) > 0 || ebook.Media.NumAudioFiles > 0 {
		writeError(w, http.StatusConflict, errors.New("pairing requires an audiobook and an available ebook-only EPUB"))
		return
	}
	store := s.manager.Store()
	s.manager.correctionMu.Lock()
	defer s.manager.correctionMu.Unlock()
	if err := recordEbook(store.DB(), abs.Library{ID: ebook.LibraryID}, ebook, "epub", file.Metadata.Filename, file.Metadata.Path); err != nil {
		writeError(w, http.StatusInternalServerError, errors.New("could not save the EPUB metadata"))
		return
	}
	if err := store.SetManualPair(audio.ID, ebook.ID); err != nil {
		writeError(w, http.StatusInternalServerError, errors.New("could not save the EPUB pairing"))
		return
	}
	writeJSON(w, http.StatusOK, EbookPair{AudioItemID: audio.ID, EbookItemID: ebook.ID, EbookTitle: ebook.Media.Metadata.Title, Manual: true, Confidence: 1})
}

func itemEPUB(item *abs.LibraryItem) *abs.EbookFile {
	file := item.Media.EbookFile
	if item.IsInvalid || item.IsMissing || file == nil || !strings.EqualFold(filepath.Ext(file.Metadata.Filename), ".epub") {
		return nil
	}
	return file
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
			if item.ID == "" || item.ID == audio.ID ||
				len(item.Media.AudioFiles) > 0 || item.Media.NumAudioFiles > 0 ||
				itemEPUB(&item) == nil {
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
