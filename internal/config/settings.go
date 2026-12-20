package config

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.yaml.in/yaml/v3"
)

//go:embed config.example.yaml
var exampleConfig []byte

var ErrLocked = errors.New("configuration is locked")

type ValidationError struct {
	Err error
}

func (e *ValidationError) Error() string { return e.Err.Error() }
func (e *ValidationError) Unwrap() error { return e.Err }

// FileConfig is the YAML-backed operator configuration. Secrets may be present
// in the file, but API views never return their values.
type FileConfig struct {
	Server         ServerFileConfig         `yaml:"server" json:"server"`
	Transcription  TranscriptionFileConfig  `yaml:"transcription" json:"transcription"`
	Audiobookshelf AudiobookshelfFileConfig `yaml:"audiobookshelf" json:"audiobookshelf"`
	Automation     AutomationFileConfig     `yaml:"automation" json:"automation"`
	Retention      RetentionFileConfig      `yaml:"retention" json:"retention"`
}

// AutomationFileConfig controls the conservative library automation loop. It
// is deliberately opt-in: with enabled=false nothing scans or transcribes on
// its own.
type AutomationFileConfig struct {
	Enabled           bool   `yaml:"enabled" json:"enabled"`
	ScanInterval      string `yaml:"scan_interval" json:"scan_interval"`
	MaxConcurrentJobs int    `yaml:"max_concurrent_jobs" json:"max_concurrent_jobs"`
	MaxJobsPerHour    int    `yaml:"max_jobs_per_hour" json:"max_jobs_per_hour"`
	MaxAttempts       int    `yaml:"max_attempts" json:"max_attempts"`
	FailureCooldown   string `yaml:"failure_cooldown" json:"failure_cooldown"`
	AutoPublish       bool   `yaml:"auto_publish" json:"auto_publish"`
}

// RetentionFileConfig controls opt-in cleanup of transient job artifacts.
// Zero values disable cleanup entirely; transcripts and metadata are never
// eligible for deletion regardless of configuration.
type RetentionFileConfig struct {
	InputKeepDays     int `yaml:"input_keep_days" json:"input_keep_days"`
	ChunkKeepDays     int `yaml:"chunk_keep_days" json:"chunk_keep_days"`
	ChapterBackupKeep int `yaml:"chapter_backup_keep" json:"chapter_backup_keep"`
}

type ServerFileConfig struct {
	Listen               string `yaml:"listen" json:"listen"`
	DataDir              string `yaml:"data_dir" json:"data_dir"`
	Workers              int    `yaml:"workers" json:"workers"`
	UploadMaxBytes       int64  `yaml:"upload_max_bytes" json:"upload_max_bytes"`
	TranscriptionTimeout string `yaml:"transcription_timeout" json:"transcription_timeout"`
}

type TranscriptionFileConfig struct {
	Endpoints            []string `yaml:"endpoints" json:"endpoints"`
	Model                string   `yaml:"model" json:"model"`
	APIKey               string   `yaml:"api_key" json:"-"`
	VTTWordTimestamps    bool     `yaml:"vtt_word_timestamps" json:"vtt_word_timestamps"`
	BackendMaxConcurrent int      `yaml:"backend_max_concurrent" json:"backend_max_concurrent"`
	ChunkingEnabled      bool     `yaml:"chunking_enabled" json:"chunking_enabled"`
	ChunkTargetDuration  string   `yaml:"chunk_target_duration" json:"chunk_target_duration"`
	ChunkMinFileDuration string   `yaml:"chunk_min_file_duration" json:"chunk_min_file_duration"`
	FFmpegPath           string   `yaml:"ffmpeg_path" json:"ffmpeg_path"`
	ChunkConcurrency     int      `yaml:"chunk_concurrency" json:"chunk_concurrency"`
}

type AudiobookshelfFileConfig struct {
	Server       string        `yaml:"server" json:"server"`
	APIKey       string        `yaml:"api_key" json:"-"`
	LibraryRoots []string      `yaml:"library_roots" json:"library_roots"`
	PathMappings []PathMapping `yaml:"path_mappings" json:"path_mappings"`
}

type LoadOptions struct {
	ConfigPath  string
	EnvFilePath string
	Create      bool
	Environ     map[string]string
}

type Runtime struct {
	Values     FileConfig
	FileValues FileConfig
	Sources    map[string]string
	ConfigPath string
	EnvFile    string
	Editor     *Editor
}

type fieldDef struct {
	Path    string
	Section string
	Label   string
	Type    string
	Env     []string
	Secret  bool
	Help    string
}

var fieldDefs = []fieldDef{
	{Path: "server.listen", Section: "Server", Label: "Listen address", Type: "string", Env: []string{"LISTEN_ADDR"}, Help: "HTTP bind address. Use 127.0.0.1:8087 for localhost-only or :8087 for all interfaces."},
	{Path: "server.data_dir", Section: "Server", Label: "Data directory", Type: "string", Env: []string{"DATA_DIR"}, Help: "Persistent job, upload, and transcript artifact store."},
	{Path: "server.workers", Section: "Server", Label: "Transcription workers", Type: "int", Env: []string{"TRANSCRIBER_WORKERS"}, Help: "Concurrent local job workers. Keep this low for GPU/NPU inference backends."},
	{Path: "server.upload_max_bytes", Section: "Server", Label: "Upload limit bytes", Type: "int64", Env: []string{"UPLOAD_MAX_BYTES"}, Help: "Total multipart upload request limit."},
	{Path: "server.transcription_timeout", Section: "Server", Label: "Transcription timeout", Type: "duration", Env: []string{"TRANSCRIPTION_TIMEOUT"}, Help: "Per-audio-file timeout such as 8h or 90m."},
	{Path: "transcription.endpoints", Section: "Transcription backends", Label: "Whisper endpoints", Type: "stringList", Env: []string{"WHISPER_ENDPOINTS", "WHISPER_ENDPOINT", "LEMONADE_URLS", "LEMONADE_URL"}, Help: "Comma-separated OpenAI-compatible transcription backend URLs. All current backends share the same model and credential."},
	{Path: "transcription.model", Section: "Transcription backends", Label: "Whisper model", Type: "string", Env: []string{"WHISPER_MODEL", "LEMONADE_TRANSCRIBE_MODEL"}, Help: "Model name sent to the transcription backend. Whisper-Large-v3-Turbo is needed for timestamped output on Lemonade."},
	{Path: "transcription.api_key", Section: "Transcription backends", Label: "Whisper API key", Type: "secret", Env: []string{"WHISPER_API_KEY", "LEMONADE_API_KEY"}, Secret: true, Help: "Optional bearer token for the transcription backend. Values are write-only in this interface."},
	{Path: "transcription.vtt_word_timestamps", Section: "Transcription backends", Label: "Word-level WebVTT", Type: "bool", Env: []string{"VTT_WORD_TIMESTAMPS"}, Help: "Emit inline word timestamp tags in WebVTT when the backend returns word timings."},
	{Path: "transcription.backend_max_concurrent", Section: "Transcription", Label: "Max concurrent requests per backend", Type: "int", Env: []string{"TRANSCRIBE_BACKEND_MAX_CONCURRENT"}, Help: "Simultaneous transcription requests sent to each backend. Whisper-class servers are effectively single-threaded; values above 1 queue inside the backend. Default 1."},
	{Path: "transcription.chunking_enabled", Section: "Long-file chunking", Label: "Chunking enabled", Type: "bool", Env: []string{"CHUNKING_ENABLED"}, Help: "Split very long audio files at silence midpoints so transcription survives backend timeouts and shows granular progress."},
	{Path: "transcription.chunk_target_duration", Section: "Long-file chunking", Label: "Target chunk duration", Type: "duration", Env: []string{"CHUNK_TARGET_DURATION"}, Help: "Nominal length of each chunk, for example 20m. Silence midpoints shift actual boundaries slightly."},
	{Path: "transcription.chunk_min_file_duration", Section: "Long-file chunking", Label: "Minimum chunked file duration", Type: "duration", Env: []string{"CHUNK_MIN_FILE_DURATION"}, Help: "Files shorter than this transcribe whole. Example: 45m."},
	{Path: "transcription.ffmpeg_path", Section: "Long-file chunking", Label: "ffmpeg path", Type: "string", Env: []string{"FFMPEG_PATH"}, Help: "Optional explicit ffmpeg binary path. Empty uses PATH lookup. Chunking silently degrades to whole-file transcription when ffmpeg is unavailable."},
	{Path: "transcription.chunk_concurrency", Section: "Long-file chunking", Label: "Parallel chunk workers", Type: "int", Env: []string{"CHUNK_CONCURRENCY"}, Help: "Parallel chunk transcription within one file. Zero means auto: one worker per configured backend. Raise only if backends tolerate parallel decode."},
	{Path: "automation.enabled", Section: "Nightly automation", Label: "Automation enabled", Type: "bool", Env: []string{"AUTOMATION_ENABLED"}, Help: "Opt-in conservative automation: transcribe books missing sidecars, shortest first. Library scanning itself is always-on whenever Audiobookshelf is configured; this flag controls only automatic transcription. Requires Audiobookshelf configuration."},
	{Path: "automation.scan_interval", Section: "Nightly automation", Label: "Scan interval", Type: "duration", Env: []string{"AUTOMATION_SCAN_INTERVAL"}, Help: "How often library coverage is rescanned, for example 24h. Scanning is read-only and runs even when automation is disabled; the chapter hygiene dashboard warns when scan data is older than this."},
	{Path: "automation.max_concurrent_jobs", Section: "Nightly automation", Label: "Max concurrent automated jobs", Type: "int", Env: []string{"AUTOMATION_MAX_JOBS"}, Help: "How many automation-created transcription jobs may run at once. Keep at 1 for a single Whisper backend."},
	{Path: "automation.max_jobs_per_hour", Section: "Nightly automation", Label: "Max jobs started per hour", Type: "int", Env: []string{"AUTOMATION_MAX_JOBS_PER_HOUR"}, Help: "Hard rate limit on automation-created jobs per rolling hour, regardless of concurrency. Zero means unlimited. Protects the backend from long overnight queues."},
	{Path: "automation.max_attempts", Section: "Nightly automation", Label: "Max attempts per book", Type: "int", Env: []string{"AUTOMATION_MAX_ATTEMPTS"}, Help: "Automatic attempts before a book is left alone. Manual transcription is always still possible."},
	{Path: "automation.failure_cooldown", Section: "Nightly automation", Label: "Failure cooldown", Type: "duration", Env: []string{"AUTOMATION_FAILURE_COOLDOWN"}, Help: "How long a failed book waits before automation retries it, for example 24h."},
	{Path: "automation.auto_publish", Section: "Nightly automation", Label: "Auto-publish sidecars", Type: "bool", Env: []string{"AUTOMATION_AUTO_PUBLISH"}, Help: "Automatically publish VTT/SRT sidecars for automation-completed jobs. Never overwrites existing sidecars; requires validated library roots."},
	{Path: "retention.input_keep_days", Section: "Artifact retention", Label: "Keep downloaded audio (days)", Type: "int", Env: []string{"RETENTION_INPUT_KEEP_DAYS"}, Help: "Expire downloaded Audiobookshelf audio this many days after the job finishes. Zero keeps downloads forever. Uploaded originals are retained."},
	{Path: "retention.chunk_keep_days", Section: "Artifact retention", Label: "Keep extracted chunks (days)", Type: "int", Env: []string{"RETENTION_CHUNK_KEEP_DAYS"}, Help: "Delete extracted chunk WAVs this many days after a job reaches a terminal state. Zero keeps chunks forever. Transcripts, corrections, and chapters are never deleted."},
	{Path: "retention.chapter_backup_keep", Section: "Artifact retention", Label: "Chapter backups per book", Type: "int", Env: []string{"RETENTION_CHAPTER_BACKUP_KEEP"}, Help: "Newest chapter backups retained per book. Older backups are pruned hourly, and backups for books removed from the library are dropped once the library scan confirms the removal. Zero keeps every backup forever."},
	{Path: "audiobookshelf.server", Section: "Audiobookshelf", Label: "Audiobookshelf server", Type: "string", Env: []string{"ABS_SERVER", "AUDIOBOOKSHELF_URL"}, Help: "Audiobookshelf base URL. Leave empty to disable integration."},
	{Path: "audiobookshelf.api_key", Section: "Audiobookshelf", Label: "Audiobookshelf API key", Type: "secret", Env: []string{"ABS_API_KEY", "AUDIOBOOKSHELF_API_KEY"}, Secret: true, Help: "Audiobookshelf API token. Values are write-only in this interface."},
	{Path: "audiobookshelf.library_roots", Section: "Audiobookshelf", Label: "Library roots", Type: "stringList", Env: []string{"ABS_LIBRARY_ROOTS"}, Help: "Comma-separated local/container library roots permitted for direct reads and sidecar publishing."},
	{Path: "audiobookshelf.path_mappings", Section: "Audiobookshelf", Label: "Path mappings", Type: "pathMappings", Env: []string{"ABS_PATH_MAP"}, Help: "One server=local absolute path mapping per line, for example /data/audiobooks=/audiobooks."},
}

func Example() []byte { return bytes.Clone(exampleConfig) }

// Load applies defaults, YAML, dotenv, and real environment values in that
// order. Dotenv is deliberately stronger than YAML so a generated config file
// does not silently override existing environment-first deployments.
func Load(options LoadOptions) (*Runtime, error) {
	environ := options.Environ
	if environ == nil {
		environ = environMap(os.Environ())
	}
	configPath := firstNonEmpty(options.ConfigPath, environ["TRANSCRIBER_CONFIG"], "./config.yaml")
	envFile := firstNonEmpty(options.EnvFilePath, environ["TRANSCRIBER_ENV_FILE"], ".env")

	dotenv, err := ReadEnvFile(envFile)
	if err != nil {
		return nil, err
	}
	fileValues, present, exists, err := readFileConfig(configPath)
	if err != nil {
		return nil, &ValidationError{Err: err}
	}
	if !exists && options.Create {
		if err := createExampleFile(configPath); err != nil {
			return nil, fmt.Errorf("create config %q: %w", configPath, err)
		}
		fileValues, present, exists, err = readFileConfig(configPath)
		if err != nil {
			return nil, &ValidationError{Err: err}
		}
	}

	values := cloneFileConfig(fileValues)
	sources := make(map[string]string)
	sourceKeys := make(map[string]string)
	for _, def := range fieldDefs {
		sources[def.Path] = "default"
	}
	if exists {
		for path := range present {
			if fieldDefFor(path) != nil {
				sources[path] = "file"
			}
		}
	}
	envErr := applyEnvironmentValues(&values, dotenv, "dotenv", sources, sourceKeys)
	if err := applyEnvironmentValues(&values, environ, "env", sources, sourceKeys); err != nil {
		envErr = errors.Join(envErr, err)
	}
	if invalid := errors.Join(envErr, validateFileConfig(&values)); invalid != nil {
		return nil, &ValidationError{Err: invalid}
	}

	editor := &Editor{
		path:        configPath,
		initialFile: cloneFileConfig(fileValues),
		active:      cloneFileConfig(values),
		sources:     sources,
		sourceKeys:  sourceKeys,
	}
	return &Runtime{
		Values:     cloneFileConfig(values),
		FileValues: cloneFileConfig(fileValues),
		Sources:    sources,
		ConfigPath: configPath,
		EnvFile:    envFile,
		Editor:     editor,
	}, nil
}

func environMap(entries []string) map[string]string {
	values := make(map[string]string, len(entries))
	for _, entry := range entries {
		key, value, ok := strings.Cut(entry, "=")
		if ok {
			values[key] = value
		}
	}
	return values
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func defaultFileConfig() (FileConfig, error) {
	var cfg FileConfig
	if err := yaml.Unmarshal(exampleConfig, &cfg); err != nil {
		return cfg, fmt.Errorf("decode embedded config example: %w", err)
	}
	return cfg, nil
}

func readFileConfig(path string) (FileConfig, map[string]bool, bool, error) {
	cfg, err := defaultFileConfig()
	present := make(map[string]bool)
	if err != nil {
		return cfg, present, false, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return cfg, present, false, nil
	}
	if err != nil {
		return cfg, present, false, fmt.Errorf("read config %q: %w", path, err)
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(&cfg); err != nil {
		return cfg, present, true, fmt.Errorf("parse config %q: %w", path, err)
	}
	var extra any
	if err := decoder.Decode(&extra); err == nil {
		return cfg, present, true, fmt.Errorf("parse config %q: expected one YAML document", path)
	} else if !errors.Is(err, io.EOF) {
		return cfg, present, true, fmt.Errorf("parse config %q: %w", path, err)
	}
	var raw any
	if err := yaml.Unmarshal(data, &raw); err == nil {
		collectLeafPaths(raw, "", present)
	}
	return cfg, present, true, nil
}

func collectLeafPaths(value any, prefix string, out map[string]bool) {
	mapping, ok := value.(map[string]any)
	if !ok {
		if prefix != "" {
			out[prefix] = true
		}
		return
	}
	for key, child := range mapping {
		path := key
		if prefix != "" {
			path = prefix + "." + key
		}
		collectLeafPaths(child, path, out)
	}
}

func createExampleFile(path string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".transcriber-config-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(exampleConfig); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Link(tmpName, path); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return nil
		}
		return err
	}
	return nil
}

func applyEnvironmentValues(cfg *FileConfig, values map[string]string, source string, sources, sourceKeys map[string]string) error {
	var problems error
	for _, def := range fieldDefs {
		value, key, ok := lookupEnvironment(values, def.Env)
		actualSource := source
		if def.Secret {
			fileNames := make([]string, 0, len(def.Env))
			for _, name := range def.Env {
				fileNames = append(fileNames, name+"_FILE")
			}
			secretFile, fileKey, fileOK := lookupEnvironment(values, fileNames)
			if fileOK {
				data, err := os.ReadFile(secretFile)
				if err != nil {
					problems = errors.Join(problems, fmt.Errorf("%s: read secret file: %w", fileKey, err))
					continue
				}
				value = strings.TrimSpace(string(data))
				key = fileKey
				ok = true
				if source == "env" {
					actualSource = "env-file"
				}
			}
		}
		if !ok {
			continue
		}
		parsed, err := parseStringFieldValue(def, value)
		if err != nil {
			problems = errors.Join(problems, fmt.Errorf("%s: %w", key, err))
			continue
		}
		if err := setFieldValue(cfg, def.Path, parsed); err != nil {
			problems = errors.Join(problems, err)
			continue
		}
		sources[def.Path] = actualSource
		sourceKeys[def.Path] = key
	}
	return problems
}

func lookupEnvironment(values map[string]string, keys []string) (string, string, bool) {
	for _, key := range keys {
		if value, ok := values[key]; ok && value != "" {
			return value, key, true
		}
	}
	return "", "", false
}

func parseStringFieldValue(def fieldDef, value string) (any, error) {
	switch def.Type {
	case "string", "duration", "secret":
		return value, nil
	case "int":
		parsed, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil {
			return nil, fmt.Errorf("expected integer: %w", err)
		}
		return parsed, nil
	case "int64":
		parsed, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
		if err != nil {
			return nil, fmt.Errorf("expected integer: %w", err)
		}
		return parsed, nil
	case "bool":
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "1", "true", "yes", "on":
			return true, nil
		case "0", "false", "no", "off":
			return false, nil
		default:
			return nil, fmt.Errorf("expected boolean, got %q", value)
		}
	case "stringList":
		return SplitCommaList(value), nil
	case "pathMappings":
		return ParsePathMappings(value)
	default:
		return nil, fmt.Errorf("unsupported setting type %q", def.Type)
	}
}

func validateFileConfig(cfg *FileConfig) error {
	var problems error
	server := cfg.Server
	if strings.TrimSpace(server.Listen) == "" {
		problems = errors.Join(problems, errors.New("server.listen must not be empty"))
	}
	if strings.TrimSpace(server.DataDir) == "" {
		problems = errors.Join(problems, errors.New("server.data_dir must not be empty"))
	}
	if server.Workers < 1 {
		problems = errors.Join(problems, errors.New("server.workers must be at least 1"))
	}
	if server.UploadMaxBytes < 1 {
		problems = errors.Join(problems, errors.New("server.upload_max_bytes must be positive"))
	}
	if timeout, err := time.ParseDuration(server.TranscriptionTimeout); err != nil || timeout <= 0 {
		problems = errors.Join(problems, fmt.Errorf("server.transcription_timeout must be a positive Go duration"))
	}

	transcription := cfg.Transcription
	if len(transcription.Endpoints) == 0 {
		problems = errors.Join(problems, errors.New("transcription.endpoints must contain at least one backend URL"))
	}
	for _, endpoint := range transcription.Endpoints {
		if !validHTTPURL(endpoint) {
			problems = errors.Join(problems, fmt.Errorf("transcription.endpoints contains invalid HTTP URL %q", endpoint))
		}
	}
	if strings.TrimSpace(transcription.Model) == "" {
		problems = errors.Join(problems, errors.New("transcription.model must not be empty"))
	}
	if target, err := time.ParseDuration(transcription.ChunkTargetDuration); err != nil || target < time.Minute {
		problems = errors.Join(problems, errors.New("transcription.chunk_target_duration must be a Go duration of at least 1m"))
	}
	if minimum, err := time.ParseDuration(transcription.ChunkMinFileDuration); err != nil || minimum <= 0 {
		problems = errors.Join(problems, errors.New("transcription.chunk_min_file_duration must be a positive Go duration"))
	}
	if transcription.ChunkConcurrency < 0 {
		problems = errors.Join(problems, errors.New("transcription.chunk_concurrency must be zero or positive"))
	}
	automation := cfg.Automation
	if scan, err := time.ParseDuration(automation.ScanInterval); err != nil || scan < time.Minute {
		problems = errors.Join(problems, errors.New("automation.scan_interval must be a Go duration of at least 1m"))
	}
	if cooldown, err := time.ParseDuration(automation.FailureCooldown); err != nil || cooldown < time.Minute {
		problems = errors.Join(problems, errors.New("automation.failure_cooldown must be a Go duration of at least 1m"))
	}
	if automation.MaxConcurrentJobs < 1 {
		problems = errors.Join(problems, errors.New("automation.max_concurrent_jobs must be at least 1"))
	}
	if automation.MaxAttempts < 1 {
		problems = errors.Join(problems, errors.New("automation.max_attempts must be at least 1"))
	}

	shelf := cfg.Audiobookshelf
	if shelf.Server != "" && !validHTTPURL(shelf.Server) {
		problems = errors.Join(problems, fmt.Errorf("audiobookshelf.server must be an HTTP or HTTPS URL"))
	}
	for _, root := range shelf.LibraryRoots {
		if !filepath.IsAbs(root) {
			problems = errors.Join(problems, fmt.Errorf("audiobookshelf.library_roots entry %q must be absolute", root))
		}
	}
	for _, mapping := range shelf.PathMappings {
		if !filepath.IsAbs(mapping.Server) || !filepath.IsAbs(mapping.Local) {
			problems = errors.Join(problems, fmt.Errorf("audiobookshelf.path_mappings entry %q=%q requires absolute paths", mapping.Server, mapping.Local))
		}
	}
	return problems
}

func validHTTPURL(value string) bool {
	parsed, err := url.Parse(strings.TrimSpace(value))
	return err == nil && parsed.Host != "" && (parsed.Scheme == "http" || parsed.Scheme == "https")
}

func cloneFileConfig(in FileConfig) FileConfig {
	out := in
	out.Transcription.Endpoints = append([]string(nil), in.Transcription.Endpoints...)
	out.Audiobookshelf.LibraryRoots = append([]string(nil), in.Audiobookshelf.LibraryRoots...)
	out.Audiobookshelf.PathMappings = append([]PathMapping(nil), in.Audiobookshelf.PathMappings...)
	return out
}

func fieldDefFor(path string) *fieldDef {
	for index := range fieldDefs {
		if fieldDefs[index].Path == path {
			return &fieldDefs[index]
		}
	}
	return nil
}

// navigateField resolves a dotted yaml path (for example
// "automation.max_attempts") to the struct field it names. Resolution is
// generic over yaml tags so newly added configuration cannot silently drift
// out of the settings system — the root cause of the automation settings
// being unconfigurable despite field definitions existing.
func navigateField(cfg *FileConfig, path string) (reflect.Value, error) {
	v := reflect.ValueOf(cfg)
	if v.Kind() == reflect.Ptr {
		v = v.Elem()
	}
	for _, segment := range strings.Split(path, ".") {
		if v.Kind() == reflect.Ptr {
			if v.IsNil() {
				return reflect.Value{}, fmt.Errorf("unknown setting %q", path)
			}
			v = v.Elem()
		}
		if v.Kind() != reflect.Struct {
			return reflect.Value{}, fmt.Errorf("unknown setting %q", path)
		}
		found := false
		typeOf := v.Type()
		for i := 0; i < typeOf.NumField(); i++ {
			tag := typeOf.Field(i).Tag.Get("yaml")
			name := strings.Split(tag, ",")[0]
			if name == segment && name != "" && name != "-" {
				v = v.Field(i)
				found = true
				break
			}
		}
		if !found {
			return reflect.Value{}, fmt.Errorf("unknown setting %q", path)
		}
	}
	return v, nil
}

func fieldValue(cfg *FileConfig, path string) any {
	v, err := navigateField(cfg, path)
	if err != nil {
		return nil
	}
	out := v.Interface()
	// Copy slices so callers cannot mutate live configuration through the
	// settings view — same guarantee the hand-written accessors provided.
	switch typed := out.(type) {
	case []string:
		return append([]string(nil), typed...)
	case []PathMapping:
		return append([]PathMapping(nil), typed...)
	}
	return out
}

func setFieldValue(cfg *FileConfig, path string, value any) error {
	v, err := navigateField(cfg, path)
	if err != nil {
		return err
	}
	if !v.CanSet() {
		return fmt.Errorf("setting %q is not writable", path)
	}
	incoming := reflect.ValueOf(value)
	if !incoming.IsValid() {
		return fmt.Errorf("setting %q received no value", path)
	}
	switch {
	case incoming.Type().AssignableTo(v.Type()):
		v.Set(incoming)
	case incoming.Type().ConvertibleTo(v.Type()) && isNumericKind(incoming.Kind()) && isNumericKind(v.Kind()):
		v.Set(incoming.Convert(v.Type()))
	default:
		return fmt.Errorf("setting %q expects %s but got %s", path, v.Type(), incoming.Type())
	}
	return nil
}

func isNumericKind(kind reflect.Kind) bool {
	switch kind {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return true
	}
	return false
}

func settingValuesEqual(a, b any) bool {
	if reflect.DeepEqual(a, b) {
		return true
	}
	aValue, bValue := reflect.ValueOf(a), reflect.ValueOf(b)
	if aValue.IsValid() && bValue.IsValid() && aValue.Kind() == reflect.Slice && bValue.Kind() == reflect.Slice {
		return aValue.Len() == 0 && bValue.Len() == 0
	}
	return false
}

// Path returns the YAML file edited by this settings editor.
func (e *Editor) Path() string {
	return e.path
}

// SettingsField is the browser-safe state for one configuration field.
type SettingsField struct {
	Value      any    `json:"value,omitempty"`
	Source     string `json:"source"`
	Editable   bool   `json:"editable"`
	Reason     string `json:"reason,omitempty"`
	EnvVar     string `json:"envVar,omitempty"`
	EnvFileVar string `json:"envFileVar,omitempty"`
	Type       string `json:"type"`
	Section    string `json:"section"`
	Label      string `json:"label"`
	Help       string `json:"help,omitempty"`
	Secret     bool   `json:"secret,omitempty"`
	Set        bool   `json:"set,omitempty"`
	Pending    any    `json:"pending,omitempty"`
	PendingSet bool   `json:"pendingSet,omitempty"`
}

type SettingsView struct {
	Fields          map[string]SettingsField `json:"fields"`
	RestartRequired bool                     `json:"restartRequired"`
	ReadOnly        bool                     `json:"readOnly"`
}

// Editor validates and persists YAML-backed settings. Changes are saved for
// the next process restart; active runtime values are not mutated.
type Editor struct {
	mu          sync.Mutex
	path        string
	initialFile FileConfig
	active      FileConfig
	sources     map[string]string
	sourceKeys  map[string]string
}

func (e *Editor) View() (SettingsView, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.viewLocked()
}

func (e *Editor) viewLocked() (SettingsView, error) {
	current, _, _, err := readFileConfig(e.path)
	if err != nil {
		return SettingsView{}, err
	}
	readOnly := e.readOnly()
	view := SettingsView{
		Fields:   make(map[string]SettingsField, len(fieldDefs)),
		ReadOnly: readOnly,
	}
	for _, def := range fieldDefs {
		if !settingValuesEqual(fieldValue(&current, def.Path), fieldValue(&e.initialFile, def.Path)) {
			view.RestartRequired = true
			break
		}
	}
	for _, def := range fieldDefs {
		activeValue := fieldValue(&e.active, def.Path)
		source := e.sources[def.Path]
		key := e.sourceKeys[def.Path]
		field := SettingsField{
			Source:  source,
			Type:    def.Type,
			Section: def.Section,
			Label:   def.Label,
			Help:    def.Help,
			Secret:  def.Secret,
			EnvVar:  firstNonEmpty(key, def.Env[0]),
		}
		if def.Secret {
			secret, _ := activeValue.(string)
			field.Set = secret != ""
			field.EnvFileVar = firstNonEmpty(key+"_FILE", def.Env[0]+"_FILE")
		} else {
			field.Value = activeValue
		}
		field.Editable = !readOnly && (source == "default" || source == "file")
		if readOnly {
			field.Reason = "configuration file is read-only"
		} else if !field.Editable {
			name := key
			if name == "" {
				name = def.Env[0]
			}
			switch source {
			case "dotenv":
				field.Reason = "overridden by .env value " + name
			case "env":
				field.Reason = "overridden by environment variable " + name
			case "env-file":
				field.Reason = "overridden by secret file variable " + name
			default:
				field.Reason = "controlled outside the YAML configuration file"
			}
		}
		initial := fieldValue(&e.initialFile, def.Path)
		saved := fieldValue(&current, def.Path)
		if !settingValuesEqual(initial, saved) {
			if def.Secret {
				field.PendingSet = true
			} else {
				field.Pending = saved
			}
		}
		view.Fields[def.Path] = field
	}
	return view, nil
}

func (e *Editor) readOnly() bool {
	info, err := os.Stat(e.path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o222 == 0 {
		return true
	}
	file, err := os.OpenFile(e.path, os.O_WRONLY, 0)
	if err != nil {
		return true
	}
	return file.Close() != nil
}

// Patch applies a YAML-shaped partial settings object and atomically rewrites
// the configuration file. The active process configuration remains unchanged.
func (e *Editor) Patch(patch map[string]any) (SettingsView, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	current, _, _, err := readFileConfig(e.path)
	if err != nil {
		return SettingsView{}, err
	}
	if e.readOnly() {
		return SettingsView{}, fmt.Errorf("%w: the config file is read-only", ErrLocked)
	}
	flattened := make(map[string]any)
	flattenPatch(patch, "", flattened)
	if len(flattened) == 0 {
		return SettingsView{}, &ValidationError{Err: errors.New("send at least one setting")}
	}

	candidate := cloneFileConfig(current)
	for path, raw := range flattened {
		def := fieldDefFor(path)
		if def == nil {
			return SettingsView{}, &ValidationError{Err: fmt.Errorf("unknown setting %q", path)}
		}
		source := e.sources[path]
		if source != "default" && source != "file" {
			key := e.sourceKeys[path]
			if key == "" {
				key = def.Env[0]
			}
			return SettingsView{}, fmt.Errorf("%w: %s is overridden by %s", ErrLocked, path, key)
		}
		value, err := parsePatchFieldValue(*def, raw)
		if err != nil {
			return SettingsView{}, &ValidationError{Err: fmt.Errorf("%s: %w", path, err)}
		}
		if err := setFieldValue(&candidate, path, value); err != nil {
			return SettingsView{}, &ValidationError{Err: err}
		}
	}
	if err := validateFileConfig(&candidate); err != nil {
		return SettingsView{}, &ValidationError{Err: err}
	}
	encoded, err := yaml.Marshal(candidate)
	if err != nil {
		return SettingsView{}, fmt.Errorf("encode settings: %w", err)
	}
	if err := writeConfigAtomic(e.path, encoded); err != nil {
		if errors.Is(err, fs.ErrPermission) {
			return SettingsView{}, fmt.Errorf("%w: the config file is read-only", ErrLocked)
		}
		return SettingsView{}, fmt.Errorf("save settings: %w", err)
	}
	return e.viewLocked()
}

func flattenPatch(value any, prefix string, out map[string]any) {
	mapping, ok := value.(map[string]any)
	if !ok {
		out[prefix] = value
		return
	}
	for key, child := range mapping {
		path := key
		if prefix != "" {
			path = prefix + "." + key
		}
		if childMap, isMap := child.(map[string]any); isMap && len(childMap) > 0 {
			flattenPatch(childMap, path, out)
		} else {
			out[path] = child
		}
	}
}

func parsePatchFieldValue(def fieldDef, raw any) (any, error) {
	switch def.Type {
	case "string", "duration", "secret":
		value, ok := raw.(string)
		if !ok {
			return nil, errors.New("expected a string")
		}
		return value, nil
	case "int":
		value, ok := integer(raw, 64)
		if !ok {
			return nil, errors.New("expected an integer")
		}
		return int(value), nil
	case "int64":
		value, ok := integer(raw, 64)
		if !ok {
			return nil, errors.New("expected an integer")
		}
		return value, nil
	case "bool":
		value, ok := raw.(bool)
		if !ok {
			return nil, errors.New("expected a boolean")
		}
		return value, nil
	case "stringList":
		return stringListValue(raw)
	case "pathMappings":
		return pathMappingsValue(raw)
	default:
		return nil, fmt.Errorf("unsupported setting type %q", def.Type)
	}
}

func integer(raw any, bits int) (int64, bool) {
	switch value := raw.(type) {
	case int:
		return int64(value), true
	case int64:
		return value, true
	case float64:
		if value == float64(int64(value)) {
			return int64(value), true
		}
	case json.Number:
		parsed, err := strconv.ParseInt(string(value), 10, bits)
		return parsed, err == nil
	}
	return 0, false
}

func stringListValue(raw any) ([]string, error) {
	switch value := raw.(type) {
	case string:
		return SplitCommaList(value), nil
	case []string:
		return append([]string(nil), value...), nil
	case []any:
		result := make([]string, 0, len(value))
		for _, entry := range value {
			text, ok := entry.(string)
			if !ok {
				return nil, errors.New("expected a list of strings")
			}
			if trimmed := strings.TrimSpace(text); trimmed != "" {
				result = append(result, trimmed)
			}
		}
		return result, nil
	default:
		return nil, errors.New("expected a list of strings or comma-separated string")
	}
}

func pathMappingsValue(raw any) ([]PathMapping, error) {
	entries, ok := raw.([]any)
	if !ok {
		return nil, errors.New("expected a list of {server, local} mappings")
	}
	result := make([]PathMapping, 0, len(entries))
	for _, entry := range entries {
		mapping, ok := entry.(map[string]any)
		if !ok {
			return nil, errors.New("each path mapping must be an object")
		}
		server, serverOK := mapping["server"].(string)
		local, localOK := mapping["local"].(string)
		if !serverOK || !localOK {
			return nil, errors.New("each path mapping requires string server and local fields")
		}
		result = append(result, PathMapping{Server: filepath.Clean(server), Local: filepath.Clean(local)})
	}
	return result, nil
}

func writeConfigAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".transcriber-config-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}
