package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

const (
	BrandName   = "JOVQO"
	AppName     = "JOVQO 中文输入法"
	AuthorName  = "JOVQO"
	Version     = "1.3.3"
	DefaultPort = 18620
)

// InputMode represents the active Chinese input scheme.
type InputMode string

const (
	ModePinyin     InputMode = "pinyin"     // 全拼/简拼
	ModeShuangpin  InputMode = "shuangpin"  // 双拼
	ModeWubi86     InputMode = "wubi86"     // 五笔86
	ModeWubi98     InputMode = "wubi98"     // 五笔98
	ModeWubiPinyin InputMode = "wubipinyin" // 五笔拼音混输
)

// ShuangpinScheme enumerates supported Double Pinyin layouts.
type ShuangpinScheme string

const (
	SPXiaohe    ShuangpinScheme = "xiaohe"    // 小鹤双拼
	SPZiranma   ShuangpinScheme = "ziranma"   // 自然码
	SPMicrosoft ShuangpinScheme = "microsoft" // 微软双拼
	SPSogou     ShuangpinScheme = "sogou"     // 搜狗双拼
	SPABC       ShuangpinScheme = "abc"       // 智能ABC
)

// FuzzyConfig holds individually toggleable fuzzy pinyin rules.
type FuzzyConfig struct {
	Enabled bool `json:"enabled"`
	ZZh     bool `json:"z_zh"`
	CCh     bool `json:"c_ch"`
	SSh     bool `json:"s_sh"`
	LN      bool `json:"l_n"`
	FH      bool `json:"f_h"`
	RL      bool `json:"r_l"`
	KG      bool `json:"k_g"`
	AnAng   bool `json:"an_ang"`
	EnEng   bool `json:"en_eng"`
	InIng   bool `json:"in_ing"`
	IanIang bool `json:"ian_iang"`
	UanUang bool `json:"uan_uang"`
}

// ThemeConfig controls the  Deep Pine Green + Gold appearance.
type ThemeConfig struct {
	Preset          string  `json:"preset"`           // pine_gold_glass | obsidian_pine_gold | mist_pine_gold | compact_gold
	PrimaryColor    string  `json:"primary_color"`    // #0B241B
	AccentGold      string  `json:"accent_gold"`      // #D4AF37
	GlassOpacity    float64 `json:"glass_opacity"`    // 0.78
	BlurRadius      int     `json:"blur_radius"`      // 24
	BorderRadius    int     `json:"border_radius"`    // 16
	FontSize        int     `json:"font_size"`        // 20
	CandidateLayout string  `json:"candidate_layout"` // horizontal | vertical
	CandidateCount  int     `json:"candidate_count"`  // 5..9
	ShowPinyinHint  bool    `json:"show_pinyin_hint"`
	ShowWubiCode    bool    `json:"show_wubi_code"`
	ShowStatusBar   bool    `json:"show_status_bar"`
	LiquidGlow      bool    `json:"liquid_glow"`
}

// CloudConfig configures cloud lexicon & domain packs.
// Cloud online candidates are STRICTLY OFF by default on fresh install, upgrade migration, and reset.
type CloudConfig struct {
	Enabled       bool     `json:"enabled"`        // Master cloud switch (default false; online requires OnlineConsent)
	OnlineConsent bool     `json:"online_consent"` // Explicit user consent after disclosure of uploaded data/provider/purpose
	Provider      string   `json:"provider"`       // local_packs | custom_http | google_ime_compat
	CustomURL     string   `json:"custom_url"`     // Optional custom cloud candidate endpoint
	TimeoutMs     int      `json:"timeout_ms"`     // Default 450ms
	ActivePacks   []string `json:"active_packs"`   // Offline local packs: tech, finance, medical, idiom, internet
}

// DictUpdateConfig: periodic hotword/dictionary download (download-only, never uploads input).
type DictUpdateConfig struct {
	Enabled      bool   `json:"enabled"`       // Default true; settings toggle
	IntervalDays int    `json:"interval_days"` // Default 7
	LastCheck    string `json:"last_check"`    // RFC3339, empty = never
	SourceURL    string `json:"source_url"`    // Empty = built-in public source (rime-ice, GPL-3.0)
}

// SyncConfig configures dictionary and settings synchronization.
type SyncConfig struct {
	Mode          string `json:"mode"`        // manual | folder | webdav
	SyncFolder    string `json:"sync_folder"` // e.g. OneDrive / Dropbox folder
	WebDAVURL     string `json:"webdav_url"`
	WebDAVUser    string `json:"webdav_user"`
	WebDAVPass    string `json:"webdav_pass"` // Stored locally only, never logged
	EncryptBackup bool   `json:"encrypt_backup"`
	AutoSyncMin   int    `json:"auto_sync_min"` // 0 = manual
	LastSyncAt    string `json:"last_sync_at"`
}

// VoiceConfig configures voice input integration.
type VoiceConfig struct {
	Engine          string `json:"engine"`   // webspeech | windows_sapi | whisper_local
	Language        string `json:"language"` // zh-CN
	AutoPunctuation bool   `json:"auto_punctuation"`
	WhisperEndpoint string `json:"whisper_endpoint"` // e.g. http://127.0.0.1:8178/inference
}

// PrivacyConfig enforces Zero Telemetry and Incognito/Privacy mode.
type PrivacyConfig struct {
	PrivacyMode         bool `json:"privacy_mode"`           // Master incognito switch
	ZeroTelemetry       bool `json:"zero_telemetry"`         // Always true (architectural invariant)
	PauseLearningInPriv bool `json:"pause_learning_in_priv"` // Stop user word/bigram learning in privacy mode
	PauseClipInPriv     bool `json:"pause_clip_in_priv"`     // Stop clipboard history capture in privacy mode
	BlockNetworkInPriv  bool `json:"block_network_in_priv"`  // Hard block all outbound cloud/sync calls in privacy mode
	FilterSensitiveClip bool `json:"filter_sensitive_clip"`  // Skip passwords/tokens from clipboard history
}

// QuickPhrase represents a customizable abbreviation expansion.
type QuickPhrase struct {
	ID       string `json:"id"`
	Trigger  string `json:"trigger"`
	Content  string `json:"content"`
	Category string `json:"category"`
	Dynamic  bool   `json:"dynamic"`
	Enabled  bool   `json:"enabled"`
}

// HotkeyConfig configures global Windows hotkeys.
type HotkeyConfig struct {
	ToggleIME       string `json:"toggle_ime"`       // Win+Space (TSF)
	ToggleLang      string `json:"toggle_lang"`      // Shift
	TogglePrivacy   string `json:"toggle_privacy"`   // Ctrl+Shift+P
	OpenClipboard   string `json:"open_clipboard"`   // Ctrl+Shift+V
	OpenHandwriting string `json:"open_handwriting"` // Ctrl+Shift+H
	OpenEmoji       string `json:"open_emoji"`       // Ctrl+Shift+E
	OpenVoice       string `json:"open_voice"`       // Ctrl+Shift+M
}

const CurrentSchemaVersion = 2

// Config is the complete persisted configuration for JOVQO IME.
type Config struct {
	SchemaVersion     int              `json:"schema_version"`
	Language          string           `json:"language"` // zh-CN | en
	Brand             string           `json:"brand"`
	Author            string           `json:"author"`
	Version           string           `json:"version"`
	Enabled           bool             `json:"enabled"`         // System IME active
	ChineseMode       bool             `json:"chinese_mode"`    // true=中文, false=英文
	FullWidthPunc     bool             `json:"full_width_punc"` // 中文标点
	InputMode         InputMode        `json:"input_mode"`
	ShuangpinScheme   ShuangpinScheme  `json:"shuangpin_scheme"`
	MixedEnglish      bool             `json:"mixed_english"`       // 中英混输
	SmartCorrection   bool             `json:"smart_correction"`    // 拼写纠错
	SmartAssociation  bool             `json:"smart_association"`   // 智能联想
	EmojiTrigger      bool             `json:"emoji_trigger"`       // 候选条表情触发
	EmojiFallbackMode string           `json:"emoji_fallback_mode"` // auto | classic | kaomoji | text
	QuickPhraseEnable bool             `json:"quick_phrase_enable"` // 快捷短语
	ClipboardEnable   bool             `json:"clipboard_enable"`    // 剪贴板历史
	ClipboardMaxItems int              `json:"clipboard_max_items"`
	AutoStartWindows  bool             `json:"auto_start_windows"` // Default false (optional & revocable)
	Fuzzy             FuzzyConfig      `json:"fuzzy"`
	Theme             ThemeConfig      `json:"theme"`
	Cloud             CloudConfig      `json:"cloud"`
	DictUpdate        DictUpdateConfig `json:"dict_update"`
	Sync              SyncConfig       `json:"sync"`
	Voice             VoiceConfig      `json:"voice"`
	Privacy           PrivacyConfig    `json:"privacy"`
	Hotkeys           HotkeyConfig     `json:"hotkeys"`
	QuickPhrases      []QuickPhrase    `json:"quick_phrases"`
}

// DefaultConfig returns the polished default settings for JOVQO IME.
// Cloud online candidates and AutoStart are strictly OFF by default.
func DefaultConfig() *Config {
	return &Config{
		SchemaVersion:     CurrentSchemaVersion,
		Language:          "zh-CN",
		Brand:             BrandName,
		Author:            AuthorName,
		Version:           Version,
		Enabled:           true,
		ChineseMode:       true,
		FullWidthPunc:     true,
		InputMode:         ModePinyin,
		ShuangpinScheme:   SPXiaohe,
		MixedEnglish:      true,
		SmartCorrection:   true,
		SmartAssociation:  true,
		EmojiTrigger:      true,
		EmojiFallbackMode: "auto",
		QuickPhraseEnable: true,
		ClipboardEnable:   true,
		ClipboardMaxItems: 120,
		AutoStartWindows:  false,
		Fuzzy: FuzzyConfig{
			Enabled: false,
			ZZh:     true,
			CCh:     true,
			SSh:     true,
			LN:      false,
			FH:      false,
			RL:      false,
			KG:      false,
			AnAng:   true,
			EnEng:   true,
			InIng:   true,
			IanIang: false,
			UanUang: false,
		},
		Theme: ThemeConfig{
			Preset:          "pine_gold_glass",
			PrimaryColor:    "#0A2219",
			AccentGold:      "#D4AF37",
			GlassOpacity:    0.82,
			BlurRadius:      24,
			BorderRadius:    16,
			FontSize:        20,
			CandidateLayout: "horizontal",
			CandidateCount:  7,
			ShowPinyinHint:  true,
			ShowWubiCode:    true,
			ShowStatusBar:   true,
			LiquidGlow:      true,
		},
		Cloud: CloudConfig{
			Enabled:       false, // Strictly OFF by default (zero outbound on install/upgrade/reset)
			OnlineConsent: false, // Requires explicit user opt-in consent before any online cloud request
			Provider:      "local_packs",
			CustomURL:     "",
			TimeoutMs:     450,
			ActivePacks:   []string{"tech", "internet", "idiom", "finance"},
		},
		DictUpdate: DictUpdateConfig{Enabled: true, IntervalDays: 7},
		Sync: SyncConfig{
			Mode:          "manual",
			EncryptBackup: true,
			AutoSyncMin:   0,
		},
		Voice: VoiceConfig{
			Engine:          "webspeech",
			Language:        "zh-CN",
			AutoPunctuation: true,
			WhisperEndpoint: "http://127.0.0.1:8178/inference",
		},
		Privacy: PrivacyConfig{
			PrivacyMode:         false,
			ZeroTelemetry:       true,
			PauseLearningInPriv: true,
			PauseClipInPriv:     true,
			BlockNetworkInPriv:  true,
			FilterSensitiveClip: true,
		},
		Hotkeys: HotkeyConfig{
			ToggleIME:       "Win+Space",
			ToggleLang:      "Shift",
			TogglePrivacy:   "Ctrl+Shift+P",
			OpenClipboard:   "Ctrl+Shift+V",
			OpenHandwriting: "Ctrl+Shift+H",
			OpenEmoji:       "Ctrl+Shift+E",
			OpenVoice:       "Ctrl+Shift+M",
		},
		QuickPhrases: DefaultQuickPhrases(),
	}
}

// DefaultQuickPhrases provides rich out-of-the-box triggers including dynamic macros.
func DefaultQuickPhrases() []QuickPhrase {
	return []QuickPhrase{
		{ID: "qp-jq", Trigger: "jq", Content: "JOVQO 中文输入法", Category: "品牌", Enabled: true},
		{ID: "qp-kz", Trigger: "kz", Content: "JOVQO", Category: "品牌", Enabled: true},
		{ID: "qp-rq", Trigger: "rq", Content: "{{date}}", Category: "时间", Dynamic: true, Enabled: true},
		{ID: "qp-sj", Trigger: "sj", Content: "{{time}}", Category: "时间", Dynamic: true, Enabled: true},
		{ID: "qp-dt", Trigger: "dt", Content: "{{datetime}}", Category: "时间", Dynamic: true, Enabled: true},
		{ID: "qp-xq", Trigger: "xq", Content: "{{weekday}}", Category: "时间", Dynamic: true, Enabled: true},
		{ID: "qp-nh", Trigger: "greet", Content: "您好，很高兴与您沟通！", Category: "常用", Enabled: true},
		{ID: "qp-thx", Trigger: "thx", Content: "非常感谢您的支持与配合！", Category: "常用", Enabled: true},
		{ID: "qp-sig", Trigger: "sig", Content: "—— 由 JOVQO 输入法（JOVQO）高效录入", Category: "签名", Enabled: true},
		{ID: "qp-mail", Trigger: "mymail", Content: "contact@jovqo.local", Category: "联系", Enabled: true},
	}
}

// Manager provides thread-safe config load/save operations.
type Manager struct {
	mu       sync.RWMutex
	cfg      *Config
	dataDir  string
	filePath string
}

// NewManager initializes the config manager under dataDir.
func NewManager(dataDir string) (*Manager, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	m := &Manager{
		cfg:      DefaultConfig(),
		dataDir:  dataDir,
		filePath: filepath.Join(dataDir, "config.json"),
	}
	_ = m.Load()
	return m, nil
}

// DataDir returns the persistent storage directory.
func (m *Manager) DataDir() string {
	return m.dataDir
}

// Get returns a deep-copied snapshot of the current config.
func (m *Manager) Get() Config {
	m.mu.RLock()
	defer m.mu.RUnlock()
	cp := *m.cfg
	cp.Privacy.ZeroTelemetry = true // Architectural invariant
	if m.cfg.QuickPhrases != nil {
		cp.QuickPhrases = make([]QuickPhrase, len(m.cfg.QuickPhrases))
		copy(cp.QuickPhrases, m.cfg.QuickPhrases)
	}
	if m.cfg.Cloud.ActivePacks != nil {
		cp.Cloud.ActivePacks = make([]string, len(m.cfg.Cloud.ActivePacks))
		copy(cp.Cloud.ActivePacks, m.cfg.Cloud.ActivePacks)
	}
	return cp
}

// Update replaces configuration, enforces invariants, and saves to disk.
func (m *Manager) Update(next Config) error {
	m.mu.Lock()
	next.SchemaVersion = CurrentSchemaVersion
	next.Brand = BrandName
	next.Author = AuthorName
	next.Version = Version
	next.Privacy.ZeroTelemetry = true // Always enforced
	if next.Language != "en" {
		next.Language = "zh-CN"
	}
	// Online cloud candidates MUST NEVER be enabled without explicit user consent
	if !next.Cloud.Enabled {
		next.Cloud.OnlineConsent = false
	}
	if next.Cloud.Provider != "local_packs" && !next.Cloud.OnlineConsent {
		next.Cloud.Enabled = false
		next.Cloud.Provider = "local_packs"
	}
	if next.Theme.CandidateCount < 5 {
		next.Theme.CandidateCount = 5
	}
	if next.Theme.CandidateCount > 9 {
		next.Theme.CandidateCount = 9
	}
	if next.Theme.GlassOpacity < 0.35 {
		next.Theme.GlassOpacity = 0.35
	}
	if next.Theme.GlassOpacity > 0.98 {
		next.Theme.GlassOpacity = 0.98
	}
	if next.ClipboardMaxItems < 10 {
		next.ClipboardMaxItems = 10
	}
	if next.ClipboardMaxItems > 500 {
		next.ClipboardMaxItems = 500
	}
	if next.Cloud.TimeoutMs < 100 {
		next.Cloud.TimeoutMs = 450
	}
	m.cfg = &next
	m.mu.Unlock()
	return m.Save()
}

// ResetToDefaults restores factory defaults (Cloud OFF, OnlineConsent OFF, AutoStart OFF) while preserving UI language.
func (m *Manager) ResetToDefaults(preserveLang bool) error {
	m.mu.Lock()
	lang := m.cfg.Language
	def := DefaultConfig()
	if preserveLang && (lang == "zh-CN" || lang == "en") {
		def.Language = lang
	}
	m.cfg = def
	m.mu.Unlock()
	return m.Save()
}

// Mutate applies an in-place update function safely and persists to disk.
func (m *Manager) Mutate(fn func(*Config)) error {
	m.mu.Lock()
	fn(m.cfg)
	m.cfg.SchemaVersion = CurrentSchemaVersion
	m.cfg.Brand = BrandName
	m.cfg.Author = AuthorName
	m.cfg.Version = Version
	m.cfg.Privacy.ZeroTelemetry = true
	if !m.cfg.Cloud.Enabled {
		m.cfg.Cloud.OnlineConsent = false
	}
	m.mu.Unlock()
	return m.Save()
}

// Load reads config from disk if present and applies safe upgrade migration (forcing Cloud OFF on legacy configs).
func (m *Manager) Load() error {
	m.mu.Lock()
	raw, err := os.ReadFile(m.filePath)
	if err != nil {
		m.mu.Unlock()
		return err
	}
	def := DefaultConfig()
	if err := json.Unmarshal(raw, def); err != nil {
		m.mu.Unlock()
		return err
	}
	migrated := false
	// Upgrade migration from schema < 2: force cloud candidates OFF until explicit opt-in consent
	if def.SchemaVersion < CurrentSchemaVersion {
		def.SchemaVersion = CurrentSchemaVersion
		def.Cloud.Enabled = false
		def.Cloud.OnlineConsent = false
		def.Cloud.Provider = "local_packs"
		migrated = true
	}
	if !def.Cloud.OnlineConsent && def.Cloud.Provider != "local_packs" {
		def.Cloud.Enabled = false
		def.Cloud.Provider = "local_packs"
		migrated = true
	}
	if def.Language != "en" {
		def.Language = "zh-CN"
	}
	def.Brand = BrandName
	def.Author = AuthorName
	def.Version = Version
	def.Privacy.ZeroTelemetry = true
	m.cfg = def
	m.mu.Unlock()

	if migrated {
		_ = m.Save()
	}
	return nil
}

// Save writes config to disk atomically.
func (m *Manager) Save() error {
	m.mu.RLock()
	data, err := json.MarshalIndent(m.cfg, "", "  ")
	m.mu.RUnlock()
	if err != nil {
		return err
	}
	tmp := m.filePath + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, m.filePath)
}
