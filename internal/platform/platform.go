package platform

import (
	"jovqo-ime/internal/config"
	"jovqo-ime/internal/engine"
	"jovqo-ime/internal/modules"
)

// IMEState snapshots the live native IME session state for UI synchronization.
type IMEState struct {
	Platform      string             `json:"platform"`
	HookActive    bool               `json:"hook_active"`
	Enabled       bool               `json:"enabled"`
	ChineseMode   bool               `json:"chinese_mode"`
	InputMode     string             `json:"input_mode"`
	PrivacyMode   bool               `json:"privacy_mode"`
	RawInput      string             `json:"raw_input"`
	DisplayCode   string             `json:"display_code"`
	Candidates    []engine.Candidate `json:"candidates"`
	SelectedIndex int                `json:"selected_index"`
	Page          int                `json:"page"`
	LastCommitted string             `json:"last_committed"`
	LastApp       string             `json:"last_app"`
}

// AutoStartStatus reports the real verified state across all OS auto-start persistence mechanisms.
type AutoStartStatus struct {
	Enabled          bool   `json:"enabled"`
	VerifiedClean    bool   `json:"verified_clean"`
	RegistryHKCURun  bool   `json:"registry_hkcu_run"`
	RegistryHKLMRun  bool   `json:"registry_hklm_run"`
	StartupFolderLnk bool   `json:"startup_folder_lnk"`
	ScheduledTask    bool   `json:"scheduled_task"`
	WindowsService   bool   `json:"windows_service"`
	LastAction       string `json:"last_action"`
	LastVerifiedAt   string `json:"last_verified_at"`
}

// Deps groups dependencies injected into the platform bridge.
type Deps struct {
	CfgMgr    *config.Manager
	Engine    *engine.Engine
	Clipboard *modules.ClipboardManager
	Privacy   *modules.PrivacyGuard
	OnQuit    func()
}

// Bridge defines OS-level IME integration (native Windows TSF IPC vs cross-platform desktop mode).
type Bridge interface {
	Start(uiURL string) error
	Stop()
	InjectText(text string) error
	CopyToClipboard(text string) error
	OpenPanel(tab string) error
	SetAutoStart(enable bool) error
	VerifyAutoStart() AutoStartStatus
	TriggerDictation() error
	LiveState() IMEState
	PlatformInfo() map[string]interface{}
}
