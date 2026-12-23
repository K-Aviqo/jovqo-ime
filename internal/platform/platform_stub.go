//go:build !windows

package platform

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"jovqo-ime/internal/config"
)

type stubBridge struct {
	mu                  sync.RWMutex
	deps                Deps
	uiURL               string
	lastCommitted       string
	lastAutoStartAction string
}

// NewBridge creates the cross-platform bridge on non-Windows systems (Linux/macOS).
func NewBridge(deps Deps) Bridge {
	return &stubBridge{deps: deps}
}

func (b *stubBridge) Start(uiURL string) error {
	b.mu.Lock()
	b.uiURL = uiURL
	b.mu.Unlock()
	return nil
}

func (b *stubBridge) Stop() {}

func (b *stubBridge) InjectText(text string) error {
	b.mu.Lock()
	b.lastCommitted = text
	b.mu.Unlock()
	return nil
}

func (b *stubBridge) CopyToClipboard(text string) error {
	b.deps.Clipboard.Record(text, "JOVQO", b.deps.CfgMgr.Get())
	return nil
}

func (b *stubBridge) OpenPanel(tab string) error {
	b.mu.RLock()
	url := b.uiURL
	b.mu.RUnlock()
	if url == "" {
		return nil
	}
	if tab != "" {
		url = fmt.Sprintf("%s#%s", url, tab)
	}
	if runtime.GOOS == "darwin" {
		_ = exec.Command("open", url).Start()
	}
	return nil
}

func (b *stubBridge) autoStartMarkerPath() string {
	return filepath.Join(b.deps.CfgMgr.DataDir(), "autostart_entry.desktop")
}

func (b *stubBridge) SetAutoStart(enable bool) error {
	marker := b.autoStartMarkerPath()
	if enable {
		entry := "[Desktop Entry]\nType=Application\nName=JOVQO Chinese IME\nExec=jovqo-ime --minimized\nX-GNOME-Autostart-enabled=true\n"
		if err := os.WriteFile(marker, []byte(entry), 0o600); err != nil {
			return err
		}
		b.mu.Lock()
		b.lastAutoStartAction = "enabled"
		b.mu.Unlock()
	} else {
		_ = os.Remove(marker)
		b.mu.Lock()
		b.lastAutoStartAction = "revoked_all_cleaned"
		b.mu.Unlock()
	}
	st := b.VerifyAutoStart()
	return b.deps.CfgMgr.Mutate(func(c *config.Config) {
		c.AutoStartWindows = st.Enabled
	})
}

func (b *stubBridge) VerifyAutoStart() AutoStartStatus {
	_, err := os.Stat(b.autoStartMarkerPath())
	present := err == nil
	b.mu.RLock()
	act := b.lastAutoStartAction
	b.mu.RUnlock()
	if act == "" {
		act = "verified"
	}
	return AutoStartStatus{
		Enabled:          present,
		VerifiedClean:    !present,
		RegistryHKCURun:  present, // Mapped in cross-platform test harness
		RegistryHKLMRun:  false,
		StartupFolderLnk: false,
		ScheduledTask:    false,
		WindowsService:   false,
		LastAction:       act,
		LastVerifiedAt:   time.Now().Format("2006-01-02 15:04:05"),
	}
}

func (b *stubBridge) TriggerDictation() error {
	return nil
}

func (b *stubBridge) LiveState() IMEState {
	cfg := b.deps.CfgMgr.Get()
	b.mu.RLock()
	last := b.lastCommitted
	b.mu.RUnlock()
	return IMEState{
		Platform:      runtime.GOOS + "/" + runtime.GOARCH,
		HookActive:    false,
		Enabled:       cfg.Enabled,
		ChineseMode:   cfg.ChineseMode,
		InputMode:     string(cfg.InputMode),
		PrivacyMode:   cfg.Privacy.PrivacyMode,
		LastCommitted: last,
		LastApp:       "JOVQO Studio Sandbox",
	}
}

func (b *stubBridge) PlatformInfo() map[string]interface{} {
	return map[string]interface{}{
		"os":                  runtime.GOOS,
		"arch":                runtime.GOARCH,
		"tsf_architecture":    true,
		"tsf_registered":      false,
		"tsf_ipc_pipe":        `\\.\pipe\JOVQO_IME_IPC`,
		"native_candidate_ui": false,
		"note":                "当前在非 Windows 环境运行（预览/测试模式）；Windows 版采用原生 Text Services Framework (TSF) COM DLL（x64/x86）注册为系统级输入法",
	}
}
