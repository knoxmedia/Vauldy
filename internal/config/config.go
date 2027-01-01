package config

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"knox-media/internal/branding"

	"gopkg.in/yaml.v3"
)

// Edition identifies the build variant. "commercial" for knox-media, "community" for Vauldy.
// Override this via -ldflags "-X config.Edition=community" for community builds.
var Edition = "commercial"

type Config struct {
	Server        ServerConfig             `yaml:"server"`
	Data          DataConfig               `yaml:"data"`
	Security      SecurityConfig           `yaml:"security"`
	FFmpeg        FFmpegConfig             `yaml:"ffmpeg"`
	DRMPackaging  DRMPackagingConfig       `yaml:"drm_packaging"`
	DRM           DRMConfig                `yaml:"drm"`
	PostIngest    PostIngestConfig         `yaml:"post_ingest"`
	Ingest        IngestConfig             `yaml:"ingest"`
	Scan          ScanConfig               `yaml:"scan"`
	Subtitle      SubtitleProcessingConfig `yaml:"subtitle"`
	ATrack        ATrackConfig             `yaml:"atrack"`
	Lyric         LyricConfig              `yaml:"lyric"`
	PhotoClassify PhotoClassifyConfig      `yaml:"photo_classify"`
	PhotoFace     PhotoFaceConfig          `yaml:"photo_face"`
	DocTrans      DocTransConfig           `yaml:"doc_trans"`
	JIT           JITConfig                `yaml:"jit"`
	CORS          CORSConfig               `yaml:"cors"`
	// PowerPlayer is included in GET /media/:id/hls playback plans for the web player (PowerPlayer 6 setup).
	PowerPlayer PowerPlayerWebConfig `yaml:"powerplayer"`
	// Playback selects web player priority (see api/handler play.HLSInfo player_engine_order).
	Playback PlaybackConfig `yaml:"playback"`
	// EncryptedAssets configures Knox 9527 envelope encryption at rest for library ingest.
	EncryptedAssets EncryptedAssetsConfig `yaml:"encrypted_assets"`
	// Branding configures web UI title and favicon.
	Branding BrandingConfig `yaml:"branding"`
	// Scheduler configures the unified task scheduler (Phase 3+).
	Scheduler SchedulerConfig `yaml:"scheduler"`
}

// BrandingConfig controls sidebar title, document title, and favicon.
type BrandingConfig struct {
	// AppName shown in the sidebar and browser tab (default Knox-Media).
	AppName string `yaml:"app_name"`
	// FaviconPath optional custom icon (.svg/.png/.ico), relative to config.yml or absolute.
	FaviconPath string `yaml:"favicon_path"`
}

func (c *Config) BrandingAppName() string {
	if c == nil {
		return "Vauldy"
	}
	if name := strings.TrimSpace(c.Branding.AppName); name != "" {
		return name
	}
	return "Vauldy"
}

func (c *Config) ResolveBrandingFaviconPath(configPath string) string {
	if c == nil {
		return ""
	}
	return branding.ResolveFaviconPath(c.Branding.FaviconPath, configPath)
}

// PlaybackConfig controls browser player engine order in the playback plan JSON.
type PlaybackConfig struct {
	Engines PlaybackEnginesYAML `yaml:"engines"`
}

// PlaybackEnginesYAML lists engine ids: powerplayer | shaka | xgplayer.
type PlaybackEnginesYAML struct {
	// ProgressiveHLS: native direct file + clear HLS (hls, jit_hls, hls_aes_128).
	ProgressiveHLS []string `yaml:"progressive_hls"`
	HLSPowerDRM    []string `yaml:"hls_powerdrm"`
	DRM            []string `yaml:"drm"` // Widevine/FairPlay (hls_drm / DASH)
}

// PowerPlayerWebConfig maps to PowerPlayer 6 .setup() fields (baseUrl, skin, powerdrmurl, etc.).
type PowerPlayerWebConfig struct {
	BaseURL          string `yaml:"base_url"`
	Skin             string `yaml:"skin"`
	PowerDRMURL      string `yaml:"powerdrm_url"`
	WebURLParam      string `yaml:"weburlparam"`
	StatisticsServer string `yaml:"statistics_server"`
	ClientCert       string `yaml:"client_cert"`
}

// EncryptedAssetsConfig controls Knox 9527 envelope encryption at library ingest.
type EncryptedAssetsConfig struct {
	// Enabled is the global master switch; per-library encrypted_assets_enabled must also be on.
	Enabled *bool `yaml:"enabled"`
	// KEKSaltPath stores argon2 salt for KEK derivation (default: {data.dir}/kek.salt).
	KEKSaltPath string `yaml:"kek_salt_path"`
	// CleanupPlaintextDefault sets default for new libraries when cleanup column is unset.
	CleanupPlaintextDefault *bool `yaml:"cleanup_plaintext_default"`
}

func (c *Config) EncryptedAssetsEnabled() bool {
	if c == nil || c.EncryptedAssets.Enabled == nil {
		return true
	}
	return *c.EncryptedAssets.Enabled
}

func (c *Config) EncryptedAssetsCleanupDefault() bool {
	if c == nil || c.EncryptedAssets.CleanupPlaintextDefault == nil {
		return false
	}
	return *c.EncryptedAssets.CleanupPlaintextDefault
}

func (c *Config) DataEncryptedDotDir() string {
	if c == nil {
		return "./data/.encrypted"
	}
	dir := strings.TrimSpace(c.Data.Dir)
	if dir == "" {
		dir = "./data"
	}
	return filepath.Join(dir, ".encrypted")
}

func (c *Config) EncryptedAssetsStoragePath() string {
	if c == nil {
		return "./data/encrypted"
	}
	if p := strings.TrimSpace(c.Data.Encrypted); p != "" {
		return p
	}
	dir := strings.TrimSpace(c.Data.Dir)
	if dir == "" {
		dir = "./data"
	}
	return filepath.Join(dir, "encrypted")
}

func (c *Config) EncryptedAssetsKEKSaltPath() string {
	if c == nil {
		return ""
	}
	if p := strings.TrimSpace(c.EncryptedAssets.KEKSaltPath); p != "" {
		return p
	}
	dir := strings.TrimSpace(c.Data.Dir)
	if dir == "" {
		dir = "./data"
	}
	return filepath.Join(dir, "kek.salt")
}

// FileExtensionsConfig holds optional per-category file extension overrides for scan/upload.
type FileExtensionsConfig struct {
	Video    *[]string `yaml:"video"`
	Audio    *[]string `yaml:"audio"`
	Image    *[]string `yaml:"image"`
	Document *[]string `yaml:"document"`
}

// ScanConfig tunes library scan performance (ffprobe / optional file hashing).
type ScanConfig struct {
	// FileHashOnScan computes MD5 of each media file during scan for deduplication. Very slow on large files; default off.
	FileHashOnScan *bool `yaml:"file_hash_on_scan"`
	// FastFFprobe limits analyzeduration/probesize during scan metadata reads. Default on; set false if metadata is incomplete.
	FastFFprobe *bool `yaml:"fast_ffprobe"`
	// PrecapturePosterTimeoutSeconds limits after-commit poster capture. Default: 120 seconds; zero disables it.
	PrecapturePosterTimeoutSeconds *int `yaml:"precapture_poster_timeout_seconds"`
	// FileExtensions optionally replaces built-in extension maps per category (nil = defaults).
	FileExtensions *FileExtensionsConfig `yaml:"file_extensions"`
}

func defaultPostIngestGlobal() int {
	return defaultPostIngestGlobalForCPU(runtime.NumCPU())
}

func defaultPostIngestGlobalForCPU(cpu int) int {
	global := cpu / 2
	if global < 2 {
		global = 2
	}
	if global > 4 {
		global = 4
	}
	return global
}

type PostIngestConfig struct {
	MaxConcurrent                    int     `yaml:"max_concurrent"`
	PosterMaxConcurrent              int     `yaml:"poster_max_concurrent"`
	PreviewMaxConcurrent             int     `yaml:"preview_max_concurrent"`
	SubtitleMaxConcurrent            int     `yaml:"subtitle_max_concurrent"`
	SubtitleTimeoutRealtimeFactor    float64 `yaml:"subtitle_timeout_realtime_factor"`
	maxConcurrentSet                 bool
	posterMaxConcurrentSet           bool
	previewMaxConcurrentSet          bool
	subtitleMaxConcurrentSet         bool
	subtitleTimeoutRealtimeFactorSet bool
}

func (c *PostIngestConfig) UnmarshalYAML(node *yaml.Node) error {
	type plain PostIngestConfig
	var decoded plain
	if err := node.Decode(&decoded); err != nil {
		return err
	}
	*c = PostIngestConfig(decoded)
	if node.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(node.Content); i += 2 {
			switch node.Content[i].Value {
			case "max_concurrent":
				c.maxConcurrentSet = true
			case "poster_max_concurrent":
				c.posterMaxConcurrentSet = true
			case "preview_max_concurrent":
				c.previewMaxConcurrentSet = true
			case "subtitle_max_concurrent":
				c.subtitleMaxConcurrentSet = true
			case "subtitle_timeout_realtime_factor":
				c.subtitleTimeoutRealtimeFactorSet = true
			}
		}
	}
	return nil
}

func (c PostIngestConfig) Validate() error {
	if c.MaxConcurrent < 1 || c.MaxConcurrent > 32 {
		return fmt.Errorf("PostIngest.MaxConcurrent must be in [1,32]")
	}
	if c.PosterMaxConcurrent < 1 || c.PosterMaxConcurrent > 2 || c.PosterMaxConcurrent > c.MaxConcurrent {
		return fmt.Errorf("PostIngest.PosterMaxConcurrent must be in [1,2] and <= MaxConcurrent")
	}
	if c.PreviewMaxConcurrent < 1 || c.PreviewMaxConcurrent > 2 || c.PreviewMaxConcurrent > c.MaxConcurrent {
		return fmt.Errorf("PostIngest.PreviewMaxConcurrent must be in [1,2] and <= MaxConcurrent")
	}
	if c.SubtitleMaxConcurrent < 1 || c.SubtitleMaxConcurrent > c.MaxConcurrent {
		return fmt.Errorf("PostIngest.SubtitleMaxConcurrent must be in [1,MaxConcurrent]")
	}
	if c.SubtitleTimeoutRealtimeFactor <= 0 || c.SubtitleTimeoutRealtimeFactor > 10 {
		return fmt.Errorf("PostIngest.SubtitleTimeoutRealtimeFactor must be in (0,10]")
	}
	return nil
}

// SchedulerConfig is the top-level scheduler section in config.yml.
// Pointer fields enable presence-aware decoding: nil means "not explicitly set".
type SchedulerConfig struct {
	// Concurrency maps task type name to concurrency limit.
	Concurrency map[string]int `yaml:"concurrency"`
	// Resources maps resource kind (cpu, gpu, disk_read, etc.) to token budget.
	Resources map[string]int `yaml:"resources"`
	// Providers maps provider key (e.g. "provider:openai") to token budget.
	Providers map[string]int `yaml:"providers"`
	// Priority holds aging and run-now tuning.
	Priority SchedulerPriorityConfig `yaml:"priority"`
	// Presence tracking for nil-vs-zero distinction.
	concurrencySet bool
	resourcesSet   bool
	providersSet   bool
}

// SchedulerPriorityConfig holds aging and run-now tuning values.
type SchedulerPriorityConfig struct {
	AgingIntervalSec *int `yaml:"aging_interval_sec"`
	AgingStep        *int `yaml:"aging_step"`
	RunNowAmount     *int `yaml:"run_now_amount"`
	RunNowTTLSec     *int `yaml:"run_now_ttl_sec"`
	agingIntervalSet bool
	agingStepSet     bool
	runNowAmountSet  bool
	runNowTTLSecSet  bool
}

// UnmarshalYAML implements presence-aware decoding for SchedulerConfig.
func (c *SchedulerConfig) UnmarshalYAML(node *yaml.Node) error {
	type plain SchedulerConfig
	var decoded plain
	if err := node.Decode(&decoded); err != nil {
		return err
	}
	*c = SchedulerConfig(decoded)
	if node.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(node.Content); i += 2 {
			key := node.Content[i].Value
			switch key {
			case "concurrency":
				c.concurrencySet = true
			case "resources":
				c.resourcesSet = true
			case "providers":
				c.providersSet = true
			case "priority":
				// Track presence of priority sub-keys.
				valNode := node.Content[i+1]
				if valNode.Kind == yaml.MappingNode {
					for j := 0; j+1 < len(valNode.Content); j += 2 {
						switch valNode.Content[j].Value {
						case "aging_interval_sec":
							c.Priority.agingIntervalSet = true
						case "aging_step":
							c.Priority.agingStepSet = true
						case "run_now_amount":
							c.Priority.runNowAmountSet = true
						case "run_now_ttl_sec":
							c.Priority.runNowTTLSecSet = true
						}
					}
				}
			}
		}
	}
	return nil
}

// SchedulerEnabled reports whether the scheduler section was explicitly configured.
func (c *SchedulerConfig) SchedulerEnabled() bool {
	return c.concurrencySet || c.resourcesSet || c.providersSet || c.Priority.agingIntervalSet
}

// ValidateScheduler checks the scheduler configuration for correctness.
func (c SchedulerConfig) Validate() error {
	// Validate concurrency values.
	for typ, n := range c.Concurrency {
		if n < 0 {
			return fmt.Errorf("Scheduler.Concurrency[%q] must be >= 0, got %d", typ, n)
		}
	}
	// Validate resource values.
	for rk, n := range c.Resources {
		if n < 0 {
			return fmt.Errorf("Scheduler.Resources[%q] must be >= 0, got %d", rk, n)
		}
	}
	// Validate provider values.
	for pk, n := range c.Providers {
		if n < 0 {
			return fmt.Errorf("Scheduler.Providers[%q] must be >= 0, got %d", pk, n)
		}
	}
	// Validate priority values (only when explicitly set).
	if c.Priority.AgingIntervalSec != nil && *c.Priority.AgingIntervalSec <= 0 {
		return fmt.Errorf("Scheduler.Priority.AgingIntervalSec must be > 0, got %d", *c.Priority.AgingIntervalSec)
	}
	if c.Priority.AgingStep != nil && *c.Priority.AgingStep <= 0 {
		return fmt.Errorf("Scheduler.Priority.AgingStep must be > 0, got %d", *c.Priority.AgingStep)
	}
	if c.Priority.RunNowAmount != nil && *c.Priority.RunNowAmount <= 0 {
		return fmt.Errorf("Scheduler.Priority.RunNowAmount must be > 0, got %d", *c.Priority.RunNowAmount)
	}
	if c.Priority.RunNowTTLSec != nil && *c.Priority.RunNowTTLSec <= 0 {
		return fmt.Errorf("Scheduler.Priority.RunNowTTLSec must be > 0, got %d", *c.Priority.RunNowTTLSec)
	}
	return nil
}

func (c *Config) normalizePostIngest() {
	if c.PostIngest.MaxConcurrent == 0 && !c.PostIngest.maxConcurrentSet {
		c.PostIngest.MaxConcurrent = defaultPostIngestGlobal()
	}
	if c.PostIngest.PosterMaxConcurrent == 0 && !c.PostIngest.posterMaxConcurrentSet {
		c.PostIngest.PosterMaxConcurrent = min(2, c.PostIngest.MaxConcurrent)
	}
	if c.PostIngest.PreviewMaxConcurrent == 0 && !c.PostIngest.previewMaxConcurrentSet {
		c.PostIngest.PreviewMaxConcurrent = 1
	}
	if c.PostIngest.SubtitleMaxConcurrent == 0 && !c.PostIngest.subtitleMaxConcurrentSet {
		c.PostIngest.SubtitleMaxConcurrent = 1
	}
	if !c.PostIngest.subtitleTimeoutRealtimeFactorSet {
		c.PostIngest.SubtitleTimeoutRealtimeFactor = 2.0
	}
}

// compiledIngestDefaultMaxConcurrent is the compiled default for ingest.max_concurrent.
const compiledIngestDefaultMaxConcurrent = 3

// IngestConfig controls the ingest worker concurrency and internal lease timing.
type IngestConfig struct {
	// MaxConcurrent bounds simultaneous hash/probe/publication workers. Default 3; valid [1,32].
	MaxConcurrent    int `yaml:"max_concurrent"`
	maxConcurrentSet bool
}

// UnmarshalYAML tracks whether max_concurrent was explicitly set in YAML.
func (c *IngestConfig) UnmarshalYAML(node *yaml.Node) error {
	type plain IngestConfig
	var decoded plain
	if err := node.Decode(&decoded); err != nil {
		return err
	}
	*c = IngestConfig(decoded)
	if node.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(node.Content); i += 2 {
			if node.Content[i].Value == "max_concurrent" {
				c.maxConcurrentSet = true
			}
		}
	}
	return nil
}

func (c IngestConfig) Validate() error {
	if c.MaxConcurrent < 1 || c.MaxConcurrent > 32 {
		return fmt.Errorf("Ingest.MaxConcurrent must be in [1,32]")
	}
	return nil
}

func (c *Config) normalizeIngest() {
	if c.Ingest.MaxConcurrent == 0 && !c.Ingest.maxConcurrentSet {
		c.Ingest.MaxConcurrent = compiledIngestDefaultMaxConcurrent
	}
}

func defaultIngestLeaseSeconds() int          { return 120 }
func defaultIngestHeartbeatSeconds() int      { return 30 }
func defaultIngestStabilitySeconds() int      { return 5 }
func defaultIngestReconciliationSeconds() int { return 60 }

type ServerConfig struct {
	ContextPath string `yaml:"context_path"`
	Host        string `yaml:"host"`
	Port        int    `yaml:"port"`
	Mode        string `yaml:"mode"`
	// HLSMultiAudioEnabled controls whether the JIT master playlist may emit
	// EXT-X-MEDIA TYPE=AUDIO groups for pre-extracted audio tracks. When disabled,
	// audio is always embedded in the video TS (traditional single-muxed behavior).
	HLSMultiAudioEnabled *bool `yaml:"hls_multi_audio_enabled"`
}

type DataConfig struct {
	Dir       string `yaml:"dir"`
	DB        string `yaml:"db"`
	Transcode string `yaml:"transcode"`
	Preview   string `yaml:"preview"`
	Subtitle  string `yaml:"subtitle"`
	Upload    string `yaml:"upload"`
	Chunks    string `yaml:"chunks"`
	ATracks   string `yaml:"atracks"`
	Keyframes string `yaml:"keyframes"`
	// MetadataLibrary is the filesystem root for scraped posters/backdrops/logos (HTTP /metadata/library/闁?.
	// Default: {dir}/metadata/library (e.g. /data/metadata/library when data.dir is /data).
	MetadataLibrary string `yaml:"metadata_library"`
	// Static is the filesystem root for HTTP path /static/ (e.g. PowerPlayer assets under static/powerplayer6/).
	Static string `yaml:"static"`
	// Encrypted is the root for Knox 9527 .enc assets (default: {dir}/encrypted).
	Encrypted string `yaml:"encrypted"`
}

// SubtitleProcessing configures post-processing (sidecar scan, embedded extract, optional ASR).
type SubtitleProcessingConfig struct {
	// AutoOnScan inserts a pending subtitle_task when library scan discovers a new video.
	// Nil means true (backward compatible with older config files).
	AutoOnScan   *bool              `yaml:"auto_on_scan"`
	ASR          ASRConfig          `yaml:"asr"`
	GraphicalOCR GraphicalOCRConfig `yaml:"graphical_ocr"`
	// AIProofread enables LLM-based correction of ASR/OCR subtitle text after recognition.
	// Only active when at least one ai_provider_config is enabled. Nil means true.
	AIProofread *bool `yaml:"ai_proofread"`
}

// ATrackConfig controls audio track extraction behavior.
type ATrackConfig struct {
	// AutoOnScan inserts a waiting atrack_task when library scan discovers a new video.
	AutoOnScan *bool `yaml:"auto_on_scan"`
}

// LyricConfig controls automatic lyric recognition on music library scan.
type LyricConfig struct {
	// AutoOnScan inserts a pending lyric_task when scan discovers a new audio track without lyrics.
	AutoOnScan *bool `yaml:"auto_on_scan"`
}

// PhotoClassifyConfig controls AI photo tagging for photo libraries.
type PhotoClassifyConfig struct {
	// AutoOnScan enqueues photo_classify_task when scan discovers a new image in a photo library.
	AutoOnScan *bool `yaml:"auto_on_scan"`
	// Engine: auto (onnx if model exists else heuristic), heuristic, onnx.
	Engine     string `yaml:"engine"`
	PythonPath string `yaml:"python_path"`
	ScriptPath string `yaml:"script_path"`
	ModelPath  string `yaml:"model_path"`
	LabelsPath string `yaml:"labels_path"`
}

func (c *Config) PhotoClassifyAutoOnScan() bool {
	if c == nil || c.PhotoClassify.AutoOnScan == nil {
		return true
	}
	return *c.PhotoClassify.AutoOnScan
}

func (c *Config) PhotoClassifyEngine() string {
	if c == nil {
		return "auto"
	}
	e := strings.TrimSpace(c.PhotoClassify.Engine)
	if e == "" {
		return "auto"
	}
	return e
}

// PhotoFaceConfig controls face detection and clustering for photo libraries.
type PhotoFaceConfig struct {
	AutoOnScan          *bool   `yaml:"auto_on_scan"`
	PythonPath          string  `yaml:"python_path"`
	ScriptPath          string  `yaml:"script_path"`
	SimilarityThreshold float32 `yaml:"similarity_threshold"`
	// MaxConcurrent limits simultaneous face-detect jobs (ffmpeg + InsightFace).
	MaxConcurrent int `yaml:"max_concurrent"`
	// BatchLimit is the max tasks started per scheduler tick.
	BatchLimit int `yaml:"batch_limit"`
	// PollIntervalSeconds controls how often the face worker loop runs.
	PollIntervalSeconds int `yaml:"poll_interval_seconds"`
	// FailedRetryMinutes waits before re-queuing failed tasks (avoids CPU spin on bad inputs).
	FailedRetryMinutes int `yaml:"failed_retry_minutes"`
	// ThumbnailRepairBatch bounds historical face thumbnail checks per scheduler tick.
	ThumbnailRepairBatch      int `yaml:"thumbnail_repair_batch"`
	ThumbnailRepairAuditHours int `yaml:"thumbnail_repair_audit_hours"`
}

func (c *Config) PhotoFaceAutoOnScan() bool {
	if c == nil || c.PhotoFace.AutoOnScan == nil {
		return true
	}
	return *c.PhotoFace.AutoOnScan
}

func (c *Config) PhotoFaceSimilarityThreshold() float32 {
	if c == nil || c.PhotoFace.SimilarityThreshold <= 0 {
		return 0.45
	}
	return c.PhotoFace.SimilarityThreshold
}

func (c *Config) PhotoFaceMaxConcurrent() int {
	if c == nil || c.PhotoFace.MaxConcurrent <= 0 {
		return 1
	}
	return c.PhotoFace.MaxConcurrent
}

func (c *Config) PhotoFaceBatchLimit() int {
	if c == nil || c.PhotoFace.BatchLimit <= 0 {
		return 1
	}
	return c.PhotoFace.BatchLimit
}

func (c *Config) PhotoFacePollIntervalSeconds() int {
	if c == nil || c.PhotoFace.PollIntervalSeconds <= 0 {
		return 10
	}
	return c.PhotoFace.PollIntervalSeconds
}

func (c *Config) PhotoFaceThumbnailRepairBatch() int {
	if c == nil || c.PhotoFace.ThumbnailRepairBatch <= 0 {
		return 32
	}
	return c.PhotoFace.ThumbnailRepairBatch
}

func (c *Config) PhotoFaceFailedRetryMinutes() int {
	if c == nil || c.PhotoFace.FailedRetryMinutes <= 0 {
		return 60
	}
	return c.PhotoFace.FailedRetryMinutes
}

// DocTransConfig controls document conversion for Office preview.
type DocTransConfig struct {
	Enabled         *bool    `yaml:"enabled"`
	EngineOrder     []string `yaml:"engine_order"`
	LibreOfficePath string   `yaml:"libreoffice_path"`
	SofficePath     string   `yaml:"soffice_path"`
	OfficePath      string   `yaml:"office_path"`
	WPSPath         string   `yaml:"wps_path"`
	CacheDir        string   `yaml:"cache_dir"`
	CacheTTLDays    int      `yaml:"cache_ttl_days"`
	TimeoutSeconds  int      `yaml:"timeout_seconds"`
}

func (c *Config) DocTransEnabled() bool {
	if c == nil || c.DocTrans.Enabled == nil {
		return true
	}
	return *c.DocTrans.Enabled
}

func (c *Config) DocTransCacheTTLDays() int {
	if c == nil || c.DocTrans.CacheTTLDays <= 0 {
		return 30
	}
	return c.DocTrans.CacheTTLDays
}

func (c *Config) DocTransTimeoutSeconds() int {
	if c == nil || c.DocTrans.TimeoutSeconds <= 0 {
		return 180
	}
	return c.DocTrans.TimeoutSeconds
}

// JITConfig controls just-in-time transcode behavior.
type JITConfig struct {
	// ContinuousHLSEnabled when true, the transcodeworker uses a single long-running
	// ffmpeg process with -f segment muxer to output all TS segments for a bitrate,
	// instead of launching one ffmpeg per segment. Reduces overhead and avoids
	// keyframe bursts at segment boundaries. Default: true.
	ContinuousHLSEnabled *bool `yaml:"continuous_hls_enabled"`
}

// GraphicalOCR enables Tesseract-based OCR for bitmap subtitles (PGS, VobSub, etc.).
type GraphicalOCRConfig struct {
	Enabled        bool   `yaml:"enabled"`
	TesseractPath  string `yaml:"tesseract_path"`
	TessdataPrefix string `yaml:"tessdata_prefix"`
	Languages      string `yaml:"languages"`
	PythonPath     string `yaml:"python_path"`
	ScriptPath     string `yaml:"script_path"`
	PgsripPath     string `yaml:"pgsrip_path"`
	MkvextractPath string `yaml:"mkvextract_path"`
	MkvmergePath   string `yaml:"mkvmerge_path"`
}

// ASRConfig optional speech-to-text when no subtitles are present.
type ASRConfig struct {
	Provider    string   `yaml:"provider"`
	Engine      string   `yaml:"engine"` // whisper | faster-whisper | paraformer
	Model       string   `yaml:"model"`
	Language    string   `yaml:"language"`
	Device      string   `yaml:"device"`
	WhisperPath string   `yaml:"whisper_path"`
	ExtraArgs   []string `yaml:"extra_args"`
	Shell       string   `yaml:"shell"`
}

type SecurityConfig struct {
	JWTSecret  string `yaml:"jwt_secret"`
	TokenHours int    `yaml:"token_hours"`
	KIDVersion string `yaml:"kid_version"`
	SigVersion string `yaml:"sig_version"`
}

type FFmpegConfig struct {
	FFprobePath string `yaml:"ffprobe_path"`
	FFmpegPath  string `yaml:"ffmpeg_path"`
}

// DRMPackagingConfig selects how CENC fMP4 HLS is produced. EngineOrder lists packagers
// in priority: first is tried, then the next on failure (e.g. shaka, ffmpeg).
type DRMPackagingConfig struct {
	// EngineOrder allows only "shaka" and "ffmpeg" (case-insensitive, duplicates removed).
	// If empty, defaults to shaka then ffmpeg.
	EngineOrder []string `yaml:"engine_order"`
	// ShakaPackagerPath to the shaka/packager binary. Required for the shaka engine; empty skips shaka and uses the next engine.
	ShakaPackagerPath string `yaml:"shaka_packager_path"`
	// SegmentSeconds is HLS segment / chunk length in seconds; default 4.
	SegmentSeconds int `yaml:"segment_seconds"`
}

type CORSConfig struct {
	AllowOrigins []string `yaml:"allow_origins"`
}

// DRMConfig contains runtime DRM service integration settings.
type DRMConfig struct {
	Widevine WidevineConfig `yaml:"widevine"`
	PowerDRM PowerDRMConfig `yaml:"powerdrm"`
}

type WidevineConfig struct {
	// Enabled controls whether DRM/Widevine packaging mode is available.
	Enabled *bool `yaml:"enabled"`
	// EmitServiceCertURL when true adds widevine_service_cert_url to the HLS DRM
	// playback plan (requires private_module_url). Default false: CDM uses in-band
	// SERVICE_CERTIFICATE_REQUEST on the license endpoint instead.
	EmitServiceCertURL bool `yaml:"emit_service_cert_url"`
	// PrivateModuleURL points to a privately deployed compliant widevine
	// license module. When configured, backend uses raw challenge passthrough.
	PrivateModuleURL string `yaml:"private_module_url"`
	// Optional bearer token for the private module.
	PrivateModuleToken string `yaml:"private_module_token"`
	// Request timeout to private module.
	PrivateModuleTimeoutSeconds int `yaml:"private_module_timeout_seconds"`
}

type PowerDRMConfig struct {
	// Enabled rewrites packaged HLS EXT-X-KEY to PowerDRM format.
	Enabled bool `yaml:"enabled"`
}

func Load(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	var c Config
	if err := yaml.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	if c.Server.Host == "" {
		c.Server.Host = "0.0.0.0"
	}
	if c.Server.Port == 0 {
		c.Server.Port = 8200
	}
	c.Server.ContextPath = NormalizeContextPath(c.Server.ContextPath)
	if c.Data.Dir == "" {
		c.Data.Dir = "./data"
	}
	if c.Data.DB == "" {
		c.Data.DB = filepath.Join(c.Data.Dir, "knox-media.db")
	}
	if c.Data.Transcode == "" {
		c.Data.Transcode = filepath.Join(c.Data.Dir, "transcode")
	}
	if c.Data.Upload == "" {
		c.Data.Upload = filepath.Join(c.Data.Dir, "upload")
	}
	if c.Data.Preview == "" {
		c.Data.Preview = filepath.Join(c.Data.Dir, "preview")
	}
	if c.Data.Subtitle == "" {
		c.Data.Subtitle = filepath.Join(c.Data.Dir, "subtitles")
	}
	if c.Data.Chunks == "" {
		c.Data.Chunks = filepath.Join(c.Data.Upload, "chunks")
	}
	if c.Data.ATracks == "" {
		c.Data.ATracks = filepath.Join(c.Data.Dir, "atracks")
	}
	if c.Data.Keyframes == "" {
		c.Data.Keyframes = filepath.Join(c.Data.Dir, "keyframes")
	}
	if c.Data.Static == "" {
		c.Data.Static = filepath.Join(c.Data.Dir, "static")
	}
	if c.Data.MetadataLibrary == "" {
		c.Data.MetadataLibrary = filepath.Join(c.Data.Dir, "metadata", "library")
	}
	if c.Security.TokenHours == 0 {
		c.Security.TokenHours = 168
	}
	if c.Security.JWTSecret == "" {
		c.Security.JWTSecret = "knox-media-dev-secret"
	}
	if c.Security.KIDVersion == "" {
		c.Security.KIDVersion = "v1"
	}
	if c.Security.SigVersion == "" {
		c.Security.SigVersion = "hmac-sha256-v1"
	}
	if c.FFmpeg.FFprobePath == "" {
		c.FFmpeg.FFprobePath = "ffprobe"
	}
	if c.FFmpeg.FFmpegPath == "" {
		c.FFmpeg.FFmpegPath = "ffmpeg"
	}
	if c.Subtitle.AutoOnScan == nil {
		t := true
		c.Subtitle.AutoOnScan = &t
	}
	if c.ATrack.AutoOnScan == nil {
		t := true
		c.ATrack.AutoOnScan = &t
	}
	if c.Lyric.AutoOnScan == nil {
		t := true
		c.Lyric.AutoOnScan = &t
	}
	if c.JIT.ContinuousHLSEnabled == nil {
		t := true
		c.JIT.ContinuousHLSEnabled = &t
	}
	if c.Server.HLSMultiAudioEnabled == nil {
		t := true
		c.Server.HLSMultiAudioEnabled = &t
	}
	if c.Scan.FastFFprobe == nil {
		t := true
		c.Scan.FastFFprobe = &t
	}
	if c.Scan.FileHashOnScan == nil {
		f := false
		c.Scan.FileHashOnScan = &f
	}
	c.normalizePostIngest()
	if err := c.PostIngest.Validate(); err != nil {
		return nil, fmt.Errorf("validate config: %w", err)
	}
	c.normalizeIngest()
	if err := c.Ingest.Validate(); err != nil {
		return nil, fmt.Errorf("validate config: %w", err)
	}
	c.normalizeDRMPackaging()
	if c.DRM.Widevine.Enabled == nil {
		t := true
		c.DRM.Widevine.Enabled = &t
	}
	if c.DRM.Widevine.PrivateModuleTimeoutSeconds <= 0 {
		c.DRM.Widevine.PrivateModuleTimeoutSeconds = 8
	}
	c.translateLegacyPostIngest()
	if err := c.Scheduler.Validate(); err != nil {
		return nil, fmt.Errorf("validate config: %w", err)
	}
	return &c, nil
}

// NormalizeDRMPackagingOrder coerces engine list to a stable order. Unknown entries
// are dropped. Empty or nil input yields default: shaka, then ffmpeg.
func NormalizeDRMPackagingOrder(order []string) []string {
	var out []string
	seen := map[string]struct{}{}
	for _, x := range order {
		s := strings.ToLower(strings.TrimSpace(x))
		if s != "shaka" && s != "ffmpeg" {
			continue
		}
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	if len(out) == 0 {
		return []string{"shaka", "ffmpeg"}
	}
	return out
}

// translateLegacyPostIngest fills scheduler concurrency keys from post_ingest
// values when the corresponding scheduler key is absent. This preserves backward
// compatibility with existing config files that only define post_ingest limits.
// Specific per-type limits take priority over the general max_concurrent.
func (c *Config) translateLegacyPostIngest() {
	if c.Scheduler.Concurrency == nil {
		c.Scheduler.Concurrency = make(map[string]int)
	}
	// Only translate when the scheduler section was not explicitly configured.
	if c.Scheduler.concurrencySet {
		return
	}
	// Apply specific per-type limits first (they take priority).
	if c.PostIngest.posterMaxConcurrentSet {
		if _, exists := c.Scheduler.Concurrency["poster"]; !exists {
			c.Scheduler.Concurrency["poster"] = c.PostIngest.PosterMaxConcurrent
		}
	}
	if c.PostIngest.previewMaxConcurrentSet {
		if _, exists := c.Scheduler.Concurrency["preview"]; !exists {
			c.Scheduler.Concurrency["preview"] = c.PostIngest.PreviewMaxConcurrent
		}
	}
	if c.PostIngest.subtitleMaxConcurrentSet {
		if _, exists := c.Scheduler.Concurrency["subtitle"]; !exists {
			c.Scheduler.Concurrency["subtitle"] = c.PostIngest.SubtitleMaxConcurrent
		}
	}
	// Then general max_concurrent for types that don't have a specific override.
	if c.PostIngest.maxConcurrentSet {
		if _, exists := c.Scheduler.Concurrency["poster"]; !exists {
			c.Scheduler.Concurrency["poster"] = c.PostIngest.MaxConcurrent
		}
	}
}

func (c *Config) normalizeDRMPackaging() {
	if c.DRMPackaging.SegmentSeconds <= 0 {
		c.DRMPackaging.SegmentSeconds = 4
	}
	c.DRMPackaging.EngineOrder = NormalizeDRMPackagingOrder(c.DRMPackaging.EngineOrder)
}

// LibraryScanFileHash reports whether the scanner should MD5 whole files (slow).
func (c *Config) LibraryScanFileHash() bool {
	if c == nil {
		return false
	}
	return c.Scan.FileHashOnScan != nil && *c.Scan.FileHashOnScan
}

// PrecapturePosterTimeout returns the after-commit poster capture timeout.
func (c *Config) PrecapturePosterTimeout() time.Duration {
	if c == nil || c.Scan.PrecapturePosterTimeoutSeconds == nil {
		return 2 * time.Minute
	}
	if *c.Scan.PrecapturePosterTimeoutSeconds <= 0 {
		return 0
	}
	return time.Duration(*c.Scan.PrecapturePosterTimeoutSeconds) * time.Second
}

// PrecapturePosterEnabled reports whether after-commit poster capture is enabled.
func (c *Config) PrecapturePosterEnabled() bool {
	return c.PrecapturePosterTimeout() > 0
}

// LibraryScanFastFFprobe reports whether to use shorter ffprobe analysis during library scan.
func (c *Config) LibraryScanFastFFprobe() bool {
	if c == nil {
		return true
	}
	if c.Scan.FastFFprobe == nil {
		return true
	}
	return *c.Scan.FastFFprobe
}

// SubtitleAutoOnScan reports whether scan should enqueue pending subtitle tasks for new videos.
func (c *Config) SubtitleAutoOnScan() bool {
	if c == nil {
		return false
	}
	if c.Subtitle.AutoOnScan == nil {
		return true
	}
	return *c.Subtitle.AutoOnScan
}

// SubtitleAIProofreadEnabled reports whether LLM proofreading should run on ASR/OCR subtitle output.
// Nil means true (applies only when an enabled ai_provider_config exists at runtime).
func (c *Config) SubtitleAIProofreadEnabled() bool {
	if c == nil {
		return false
	}
	if c.Subtitle.AIProofread == nil {
		return true
	}
	return *c.Subtitle.AIProofread
}

// ATrackAutoOnScan reports whether scan should enqueue atrack tasks for new videos.
func (c *Config) ATrackAutoOnScan() bool {
	if c == nil {
		return false
	}
	if c.ATrack.AutoOnScan == nil {
		return true
	}
	return *c.ATrack.AutoOnScan
}

// LyricAutoOnScan reports whether scan should enqueue lyric tasks for new audio in music libraries.
func (c *Config) LyricAutoOnScan() bool {
	if c == nil {
		return false
	}
	if c.Lyric.AutoOnScan == nil {
		return true
	}
	return *c.Lyric.AutoOnScan
}

// HLSMultiAudioEnabled reports whether JIT master playlist may emit separate audio groups.
func (c *Config) HLSMultiAudioEnabled() bool {
	if c == nil {
		return false
	}
	if c.Server.HLSMultiAudioEnabled == nil {
		return true
	}
	return *c.Server.HLSMultiAudioEnabled
}

// JITContinuousHLSEnabled reports whether continuous HLS transcode mode is active.
func (c *Config) JITContinuousHLSEnabled() bool {
	if c == nil {
		return false
	}
	if c.JIT.ContinuousHLSEnabled == nil {
		return true
	}
	return *c.JIT.ContinuousHLSEnabled
}

func (c *Config) Addr() string {
	return fmt.Sprintf("%s:%d", c.Server.Host, c.Server.Port)
}

// NormalizedContextPath returns the server context path as "" (root) or
// "/prefix" (leading slash, no trailing slash).
func (c *Config) NormalizedContextPath() string {
	if c == nil {
		return ""
	}
	return NormalizeContextPath(c.Server.ContextPath)
}

// NormalizeContextPath coerces a user-supplied context path to the canonical
// form used by routing and URL builders: "" or "/prefix" with single slashes.
func NormalizeContextPath(raw string) string {
	cp := strings.TrimSpace(raw)
	if cp == "" || cp == "/" {
		return ""
	}
	// Collapse repeated slashes: "//powermedia//" → "/powermedia".
	for strings.Contains(cp, "//") {
		cp = strings.ReplaceAll(cp, "//", "/")
	}
	if !strings.HasPrefix(cp, "/") {
		cp = "/" + cp
	}
	cp = strings.TrimRight(cp, "/")
	if cp == "" || cp == "/" {
		return ""
	}
	return cp
}

func (c *Config) EnsureDirs() error {
	for _, d := range []string{c.Data.Dir, c.Data.Transcode, c.Data.Preview, filepath.Join(c.Data.Preview, "photos"), c.Data.Subtitle, c.Data.Upload, c.Data.Chunks, c.Data.ATracks, c.Data.Keyframes, c.Data.Static, c.Data.MetadataLibrary, c.EncryptedAssetsStoragePath(), c.DataEncryptedDotDir()} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	return nil
}

// ResolveExecutablePaths makes configured executable paths absolute using baseDir
// (typically the directory containing config.yml). This keeps relative tool paths
// stable regardless of process working directory.
func (c *Config) ResolveExecutablePaths(baseDir string) {
	if c == nil || strings.TrimSpace(baseDir) == "" {
		return
	}
	c.ResolveDataPaths(baseDir)
	c.FFmpeg.FFmpegPath = resolveMaybeRelativePath(c.FFmpeg.FFmpegPath, baseDir)
	c.FFmpeg.FFprobePath = resolveMaybeRelativePath(c.FFmpeg.FFprobePath, baseDir)
	c.DRMPackaging.ShakaPackagerPath = resolveMaybeRelativePath(c.DRMPackaging.ShakaPackagerPath, baseDir)
	c.DocTrans.LibreOfficePath = resolveMaybeRelativePath(c.DocTrans.LibreOfficePath, baseDir)
	c.DocTrans.SofficePath = resolveMaybeRelativePath(c.DocTrans.SofficePath, baseDir)
	c.DocTrans.WPSPath = resolveMaybeRelativePath(c.DocTrans.WPSPath, baseDir)
	c.DocTrans.OfficePath = resolveMaybeRelativePath(c.DocTrans.OfficePath, baseDir)
	if strings.TrimSpace(c.DocTrans.CacheDir) != "" {
		c.DocTrans.CacheDir = resolveMaybeRelativePath(c.DocTrans.CacheDir, baseDir)
	}
}

// ResolveDataPaths makes data directory settings absolute relative to baseDir.
func (c *Config) ResolveDataPaths(baseDir string) {
	if c == nil || strings.TrimSpace(baseDir) == "" {
		return
	}
	c.Data.Dir = resolveMaybeRelativePath(c.Data.Dir, baseDir)
	c.Data.DB = resolveMaybeRelativePath(c.Data.DB, baseDir)
	c.Data.Transcode = resolveMaybeRelativePath(c.Data.Transcode, baseDir)
	c.Data.Preview = resolveMaybeRelativePath(c.Data.Preview, baseDir)
	c.Data.Subtitle = resolveMaybeRelativePath(c.Data.Subtitle, baseDir)
	c.Data.Upload = resolveMaybeRelativePath(c.Data.Upload, baseDir)
	c.Data.Chunks = resolveMaybeRelativePath(c.Data.Chunks, baseDir)
	c.Data.ATracks = resolveMaybeRelativePath(c.Data.ATracks, baseDir)
	c.Data.Keyframes = resolveMaybeRelativePath(c.Data.Keyframes, baseDir)
	c.Data.Static = resolveMaybeRelativePath(c.Data.Static, baseDir)
	c.Data.MetadataLibrary = resolveMaybeRelativePath(c.Data.MetadataLibrary, baseDir)
	c.Data.Encrypted = resolveMaybeRelativePath(c.Data.Encrypted, baseDir)
	c.EncryptedAssets.KEKSaltPath = resolveMaybeRelativePath(c.EncryptedAssets.KEKSaltPath, baseDir)
}

func resolveMaybeRelativePath(p string, baseDir string) string {
	s := strings.TrimSpace(p)
	if s == "" || filepath.IsAbs(s) {
		return s
	}
	return filepath.Clean(filepath.Join(baseDir, s))
}

func (c *Config) WidevineEnabled() bool {
	if c == nil || c.DRM.Widevine.Enabled == nil {
		return true
	}
	return *c.DRM.Widevine.Enabled
}
