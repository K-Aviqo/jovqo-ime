//go:build windows

package platform

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"jovqo-ime/internal/config"
)

const (
	hkeyLocalMachine = 0x80000002
	autoStartRunPath = `Software\Microsoft\Windows\CurrentVersion\Run`
	autoStartValName = "JOVQO_IME"
	autoStartTask    = "JOVQO_IME_AutoStart"
	autoStartService = "JOVQO_IME_Service"
)

var procRegQueryValueExW = advapi32.NewProc("RegQueryValueExW")

func hasRegRunValue(root uintptr) bool {
	pKey, _ := syscall.UTF16PtrFromString(autoStartRunPath)
	pVal, _ := syscall.UTF16PtrFromString(autoStartValName)
	var hKey uintptr
	r, _, _ := procRegOpenKeyExW.Call(root, uintptr(unsafe.Pointer(pKey)), 0, keyRead, uintptr(unsafe.Pointer(&hKey)))
	if r != 0 || hKey == 0 {
		return false
	}
	defer procRegCloseKey.Call(hKey)
	var typ, sz uint32
	qr, _, _ := procRegQueryValueExW.Call(hKey, uintptr(unsafe.Pointer(pVal)), 0, uintptr(unsafe.Pointer(&typ)), 0, uintptr(unsafe.Pointer(&sz)))
	return qr == 0
}

func deleteRegRunValue(root uintptr) {
	pKey, _ := syscall.UTF16PtrFromString(autoStartRunPath)
	pVal, _ := syscall.UTF16PtrFromString(autoStartValName)
	var hKey uintptr
	r, _, _ := procRegOpenKeyExW.Call(root, uintptr(unsafe.Pointer(pKey)), 0, keySetValue, uintptr(unsafe.Pointer(&hKey)))
	if r == 0 && hKey != 0 {
		defer procRegCloseKey.Call(hKey)
		procRegDeleteValueW.Call(hKey, uintptr(unsafe.Pointer(pVal)))
	}
}

func startupShortcutPaths() []string {
	var paths []string
	if appData := os.Getenv("APPDATA"); appData != "" {
		dir := filepath.Join(appData, "Microsoft", "Windows", "Start Menu", "Programs", "Startup")
		paths = append(paths,
			filepath.Join(dir, "JOVQO-IME.lnk"),
			filepath.Join(dir, "JOVQO 中文输入法.lnk"),
		)
	}
	if progData := os.Getenv("ProgramData"); progData != "" {
		dir := filepath.Join(progData, "Microsoft", "Windows", "Start Menu", "Programs", "Startup")
		paths = append(paths,
			filepath.Join(dir, "JOVQO-IME.lnk"),
			filepath.Join(dir, "JOVQO 中文输入法.lnk"),
		)
	}
	return paths
}

func hasStartupShortcut() bool {
	for _, p := range startupShortcutPaths() {
		if _, err := os.Stat(p); err == nil {
			return true
		}
	}
	return false
}

func removeStartupShortcuts() {
	for _, p := range startupShortcutPaths() {
		_ = os.Remove(p)
	}
}

func hasScheduledTask() bool {
	cmd := exec.Command("schtasks", "/Query", "/TN", autoStartTask)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Run() == nil
}

func removeScheduledTask() {
	cmd := exec.Command("schtasks", "/Delete", "/TN", autoStartTask, "/F")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	_ = cmd.Run()
}

func hasWindowsService() bool {
	cmd := exec.Command("sc", "query", autoStartService)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.Output()
	if err != nil {
		return false
	}
	return strings.Contains(string(out), autoStartService)
}

func removeWindowsService() {
	stopCmd := exec.Command("sc", "stop", autoStartService)
	stopCmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	_ = stopCmd.Run()

	delCmd := exec.Command("sc", "delete", autoStartService)
	delCmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	_ = delCmd.Run()
}

// VerifyAutoStart inspects all 5 Windows auto-start persistence surfaces live.
func (b *winBridge) VerifyAutoStart() AutoStartStatus {
	hkcu := hasRegRunValue(hkeyCurrentUser)
	hklm := hasRegRunValue(hkeyLocalMachine)
	lnk := hasStartupShortcut()
	task := hasScheduledTask()
	svc := hasWindowsService()

	anyPresent := hkcu || hklm || lnk || task || svc
	b.mu.RLock()
	lastAct := b.lastAutoStartAction
	b.mu.RUnlock()
	if lastAct == "" {
		lastAct = "verified"
	}
	return AutoStartStatus{
		Enabled:          anyPresent,
		VerifiedClean:    !anyPresent,
		RegistryHKCURun:  hkcu,
		RegistryHKLMRun:  hklm,
		StartupFolderLnk: lnk,
		ScheduledTask:    task,
		WindowsService:   svc,
		LastAction:       lastAct,
		LastVerifiedAt:   time.Now().Format("2006-01-02 15:04:05"),
	}
}

// SetAutoStart enables HKCU Run (optional) OR revokes & cleans ALL 5 Windows auto-start residuals.
func (b *winBridge) SetAutoStart(enable bool) error {
	if enable {
		pKey, _ := syscall.UTF16PtrFromString(autoStartRunPath)
		pVal, _ := syscall.UTF16PtrFromString(autoStartValName)
		var hKey uintptr
		r, _, _ := procRegOpenKeyExW.Call(hkeyCurrentUser, uintptr(unsafe.Pointer(pKey)), 0, keySetValue, uintptr(unsafe.Pointer(&hKey)))
		if r == 0 && hKey != 0 {
			defer procRegCloseKey.Call(hKey)
			if exe, err := os.Executable(); err == nil {
				valStr, _ := syscall.UTF16FromString(`"` + exe + `" --minimized`)
				procRegSetValueExW.Call(hKey, uintptr(unsafe.Pointer(pVal)), 0, regSZ, uintptr(unsafe.Pointer(&valStr[0])), uintptr(len(valStr)*2))
			}
		}
		b.mu.Lock()
		b.lastAutoStartAction = "enabled"
		b.mu.Unlock()
	} else {
		// Revoke and thoroughly purge EVERY possible Windows auto-start persistence mechanism
		deleteRegRunValue(hkeyCurrentUser)
		deleteRegRunValue(hkeyLocalMachine)
		removeStartupShortcuts()
		removeScheduledTask()
		removeWindowsService()
		b.mu.Lock()
		b.lastAutoStartAction = "revoked_all_cleaned"
		b.mu.Unlock()
	}

	st := b.VerifyAutoStart()
	return b.deps.CfgMgr.Mutate(func(c *config.Config) {
		c.AutoStartWindows = st.Enabled
	})
}
