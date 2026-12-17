package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jeeftor/transcriber/internal/abs"
	"github.com/jeeftor/transcriber/internal/config"
	"github.com/jeeftor/transcriber/internal/inventory"
)

type itemReport struct {
	ItemID    string                 `json:"item_id"`
	LibraryID string                 `json:"library_id"`
	Library   string                 `json:"library"`
	Title     string                 `json:"title"`
	Author    string                 `json:"author,omitempty"`
	Coverage  inventory.ItemCoverage `json:"coverage"`
	Error     string                 `json:"error,omitempty"`
}

type summary struct {
	Libraries             int `json:"libraries"`
	Items                 int `json:"items"`
	ItemsComplete         int `json:"items_complete"`
	ItemsNeedingAttention int `json:"items_needing_attention"`
	AudioFiles            int `json:"audio_files"`
	CompleteFiles         int `json:"complete_files"`
	MissingVTTFiles       int `json:"missing_vtt_files"`
	MissingSRTFiles       int `json:"missing_srt_files"`
	ItemsWithEbook        int `json:"items_with_ebook"`
	Errors                int `json:"errors"`
}

type report struct {
	GeneratedAt time.Time    `json:"generated_at"`
	Summary     summary      `json:"summary"`
	Items       []itemReport `json:"items"`
}

type scanWork struct {
	library abs.Library
	itemID  string
}

func main() {
	_ = config.LoadEnvFile(env("TRANSCRIBER_ENV_FILE", ".env"))
	serverFlag := flag.String("server", firstEnv("ABS_SERVER", "AUDIOBOOKSHELF_URL"), "Audiobookshelf base URL")
	apiKey := flag.String("api-key", "", "Audiobookshelf API token (default from ABS_API_KEY/AUDIOBOOKSHELF_API_KEY)")
	libraryFilter := flag.String("library", "", "optional comma-separated library names or IDs to scan")
	format := flag.String("format", "table", "output format: table or json")
	showAll := flag.Bool("all", false, "show fully covered items in table output")
	concurrency := flag.Int("concurrency", 4, "expanded item lookup concurrency")
	timeout := flag.Duration("timeout", 2*time.Minute, "timeout per expanded item lookup")
	flag.Parse()

	if *apiKey == "" {
		*apiKey = firstEnv("ABS_API_KEY", "AUDIOBOOKSHELF_API_KEY")
	}
	if *serverFlag == "" {
		log.Fatal("ABS server is required: set ABS_SERVER or pass -server")
	}
	if *concurrency < 1 {
		log.Fatal("-concurrency must be at least 1")
	}
	if *format != "table" && *format != "json" {
		log.Fatal("-format must be table or json")
	}

	client, err := abs.NewClient(*serverFlag, *apiKey)
	if err != nil {
		log.Fatalf("configure Audiobookshelf client: %v", err)
	}
	ctx := context.Background()
	libraries, err := client.Libraries(ctx)
	if err != nil {
		log.Fatalf("list Audiobookshelf libraries: %v", err)
	}
	libraries = filterLibraries(libraries, *libraryFilter)
	if len(libraries) == 0 {
		log.Fatal("no matching Audiobookshelf book libraries")
	}

	var work []scanWork
	for _, library := range libraries {
		if library.MediaType != "" && library.MediaType != "book" {
			continue
		}
		items, err := client.AllLibraryItems(ctx, library.ID)
		if err != nil {
			log.Fatalf("list items for library %s: %v", library.Name, err)
		}
		for _, item := range items {
			work = append(work, scanWork{library: library, itemID: item.ID})
		}
	}

	items := scanItems(client, work, *concurrency, *timeout)
	result := buildReport(items)
	if *format == "json" {
		encoded, err := json.MarshalIndent(result, "", "  ")
		if err != nil {
			log.Fatalf("encode report: %v", err)
		}
		fmt.Println(string(encoded))
	} else {
		printTable(result, *showAll)
	}
	if result.Summary.Errors > 0 {
		os.Exit(2)
	}
}

func scanItems(client *abs.Client, work []scanWork, concurrency int, timeout time.Duration) []itemReport {
	jobs := make(chan scanWork)
	results := make(chan itemReport, len(work))
	var wg sync.WaitGroup
	for worker := 0; worker < concurrency; worker++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for task := range jobs {
				ctx, cancel := context.WithTimeout(context.Background(), timeout)
				item, err := client.Item(ctx, task.itemID)
				cancel()
				row := itemReport{ItemID: task.itemID, LibraryID: task.library.ID, Library: task.library.Name}
				if err != nil {
					row.Error = err.Error()
				} else {
					row.ItemID = item.ID
					row.LibraryID = item.LibraryID
					row.Title = item.Media.Metadata.Title
					row.Author = item.Media.Metadata.AuthorName
					row.Coverage = inventory.AnalyzeItem(*item)
				}
				results <- row
			}
		}()
	}
	for _, task := range work {
		jobs <- task
	}
	close(jobs)
	wg.Wait()
	close(results)

	items := make([]itemReport, 0, len(work))
	for row := range results {
		items = append(items, row)
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Library != items[j].Library {
			return items[i].Library < items[j].Library
		}
		if items[i].Title != items[j].Title {
			return items[i].Title < items[j].Title
		}
		return items[i].ItemID < items[j].ItemID
	})
	return items
}

func buildReport(items []itemReport) report {
	result := report{GeneratedAt: time.Now().UTC(), Items: items}
	libraries := make(map[string]bool)
	for _, item := range items {
		libraries[item.LibraryID] = true
		result.Summary.Items++
		if item.Error != "" {
			result.Summary.Errors++
			continue
		}
		coverage := item.Coverage
		result.Summary.AudioFiles += coverage.AudioFiles
		result.Summary.CompleteFiles += coverage.CompleteFiles
		result.Summary.MissingVTTFiles += coverage.MissingVTT
		result.Summary.MissingSRTFiles += coverage.MissingSRT
		if coverage.HasEbook {
			result.Summary.ItemsWithEbook++
		}
		if coverage.RequiresAttention {
			result.Summary.ItemsNeedingAttention++
		} else {
			result.Summary.ItemsComplete++
		}
	}
	result.Summary.Libraries = len(libraries)
	return result
}

func printTable(result report, showAll bool) {
	fmt.Printf("Audiobookshelf transcript coverage — %s\n", result.GeneratedAt.Format(time.RFC3339))
	fmt.Printf("items: %d | complete: %d | needing attention: %d | audio files: %d | complete files: %d | missing VTT: %d | missing SRT: %d | errors: %d\n\n",
		result.Summary.Items, result.Summary.ItemsComplete, result.Summary.ItemsNeedingAttention,
		result.Summary.AudioFiles, result.Summary.CompleteFiles, result.Summary.MissingVTTFiles, result.Summary.MissingSRTFiles, result.Summary.Errors)
	fmt.Printf("%-28s  %-42s  %-8s  %-8s  %-6s  %s\n", "LIBRARY", "TITLE", "FILES", "COMPLETE", "EBOOK", "STATUS")
	for _, item := range result.Items {
		if item.Error != "" {
			fmt.Printf("%-28s  %-42s  %-8s  %-8s  %-6s  error: %s\n", truncate(item.Library, 28), truncate(titleOrID(item), 42), "-", "-", "-", item.Error)
			continue
		}
		if !showAll && !item.Coverage.RequiresAttention {
			continue
		}
		status := "complete"
		if item.Coverage.RequiresAttention {
			status = fmt.Sprintf("missing vtt:%d srt:%d", item.Coverage.MissingVTT, item.Coverage.MissingSRT)
		}
		ebook := ""
		if item.Coverage.HasEbook {
			ebook = "yes"
		}
		fmt.Printf("%-28s  %-42s  %-8d  %-8d  %-6s  %s\n", truncate(item.Library, 28), truncate(titleOrID(item), 42), item.Coverage.AudioFiles, item.Coverage.CompleteFiles, ebook, status)
	}
}

func titleOrID(item itemReport) string {
	if item.Title != "" {
		return item.Title
	}
	return item.ItemID
}

func truncate(value string, width int) string {
	runes := []rune(value)
	if len(runes) <= width {
		return value
	}
	if width < 2 {
		return string(runes[:width])
	}
	return string(runes[:width-1]) + "…"
}

func filterLibraries(libraries []abs.Library, filter string) []abs.Library {
	wanted := make(map[string]bool)
	for _, entry := range config.SplitCommaList(filter) {
		wanted[strings.ToLower(entry)] = true
	}
	result := make([]abs.Library, 0, len(libraries))
	for _, library := range libraries {
		if len(wanted) == 0 || wanted[strings.ToLower(library.ID)] || wanted[strings.ToLower(library.Name)] {
			result = append(result, library)
		}
	}
	return result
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
