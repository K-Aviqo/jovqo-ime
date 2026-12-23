//go:build windows

package platform

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"jovqo-ime/internal/config"
)

const (
	menuOpenStudio  = 1001
	menuWinLangSet  = 1002
	menuToggleLang  = 1003
	menuModePinyin  = 1004
	menuModeShuang  = 1005
	menuModeWubi86  = 1006
	menuModeWubi98  = 1007
	menuHandwriting = 1008
	menuVoice       = 1009
	menuEmoji       = 1010
	menuClipboard   = 1011
	menuPrivacy     = 1012
	menuAutoStart   = 1013
	menuQuit        = 1099
)

type winBridge struct {
	mu                  sync.RWMutex
	deps                Deps
	uiURL               string
	trayHwnd            uintptr
	trayIcon            uintptr
	ipc                 *IPCHandler
	pipeSrv             *pipeServer
	stopCh              chan struct{}
	lastAutoStartAction string
}

var activeWinBridge *winBridge

// NewBridge creates the native Windows TSF daemon bridge (Named Pipe IPC + System Tray + Clipboard watcher).
// All keyboard interception and text composition/commit are performed natively by JOVQO-TSF-x64.dll / JOVQO-TSF-x86.dll
// via Windows Text Services Framework (TSF).
func NewBridge(deps Deps) Bridge {
	b := &winBridge{
		deps:   deps,
		stopCh: make(chan struct{}),
	}
	b.ipc = NewIPCHandler(deps, func(tab string) {
		_ = b.OpenPanel(tab)
	}, func() {
		b.postTrayRefresh()
	})
	b.pipeSrv = newPipeServer(b.ipc, b.stopCh)
	return b
}

func (b *winBridge) Start(uiURL string) error {
	b.mu.Lock()
	b.uiURL = uiURL
	activeWinBridge = b
	b.mu.Unlock()

	const dpiAwarePerMonitorV2 = ^uintptr(3)
	procSetProcessDpiAwarenessContext.Call(dpiAwarePerMonitorV2)

	// 1. Start multi-instance AppContainer-accessible Named Pipe TSF IPC server
	go b.pipeSrv.serve()

	// 2. Start System Tray GUI message loop
	go b.trayMessageLoop()

	// 3. Start lightweight clipboard history watcher
	go b.clipboardWatcherLoop()

	return nil
}

func (b *winBridge) Stop() {
	select {
	case <-b.stopCh:
	default:
		close(b.stopCh)
	}
	b.mu.RLock()
	trayHwnd := b.trayHwnd
	b.mu.RUnlock()
	if trayHwnd != 0 {
		procPostMessageW.Call(trayHwnd, wmDestroy, 0, 0)
	}
}

func (b *winBridge) trayMessageLoop() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hInst, _, _ := procGetModuleHandleW.Call(0)
	trayClass, _ := syscall.UTF16PtrFromString("JOVQO_TSF_TRAY_WND")
	wndProcCB := syscall.NewCallback(winTrayWndProc)

	wc := wndClassExW{
		CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		LpfnWndProc:   wndProcCB,
		HInstance:     hInst,
		LpszClassName: trayClass,
	}
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	trayHwnd, _, _ := procCreateWindowExW.Call(
		wsExToolWindow,
		uintptr(unsafe.Pointer(trayClass)),
		0,
		wsPopup,
		0, 0, 0, 0,
		0, 0, hInst, 0,
	)

	icon := createPineGoldTrayIcon()
	b.mu.Lock()
	b.trayHwnd = trayHwnd
	b.trayIcon = icon
	b.mu.Unlock()

	if trayHwnd != 0 {
		b.addOrUpdateTrayIcon(nimAdd)
	}

	var m msg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}

	if trayHwnd != 0 {
		b.removeTrayIcon()
	}
}

func winTrayWndProc(hwnd uintptr, message uint32, wParam, lParam uintptr) uintptr {
	b := activeWinBridge
	if b == nil {
		r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(message), wParam, lParam)
		return r
	}

	switch message {
	case wmUpdateTray:
		b.addOrUpdateTrayIcon(nimModify)
		return 0
	case wmTrayCallback:
		switch uint32(lParam) {
		case wmLButtonUp:
			go b.OpenPanel("sandbox")
		case wmRButtonUp:
			b.showTrayMenu(hwnd)
		}
		return 0
	case wmCommand:
		b.handleTrayCommand(uint32(wParam & 0xFFFF))
		return 0
	case wmDestroy:
		procPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(message), wParam, lParam)
	return r
}

func (b *winBridge) postTrayRefresh() {
	b.mu.RLock()
	hwnd := b.trayHwnd
	b.mu.RUnlock()
	if hwnd != 0 {
		procPostMessageW.Call(hwnd, wmUpdateTray, 0, 0)
	}
}

func (b *winBridge) addOrUpdateTrayIcon(action uint32) {
	cfg := b.deps.CfgMgr.Get()
	lang := "中"
	if !cfg.ChineseMode {
		lang = "英"
	}
	priv := ""
	if cfg.Privacy.PrivacyMode {
		priv = " | 隐私零遥测"
	}
	tip := fmt.Sprintf("JOVQO 中文输入法 (TSF 系统级 · JOVQO) | %s·%s%s", lang, inputModeLabel(cfg.InputMode), priv)

	var nid notifyIconDataW
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.HWnd = b.trayHwnd
	nid.UID = 1
	nid.UFlags = nifMessage | nifIcon | nifTip
	nid.UCallbackMessage = wmTrayCallback
	nid.HIcon = b.trayIcon
	if u16, err := syscall.UTF16FromString(tip); err == nil {
		copy(nid.SzTip[:], u16)
	}
	procShellNotifyIconW.Call(uintptr(action), uintptr(unsafe.Pointer(&nid)))
}

func (b *winBridge) removeTrayIcon() {
	var nid notifyIconDataW
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.HWnd = b.trayHwnd
	nid.UID = 1
	procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
}

func (b *winBridge) showTrayMenu(hwnd uintptr) {
	cfg := b.deps.CfgMgr.Get()
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	defer procDestroyMenu.Call(menu)

	addItem := func(id uintptr, label string, checked bool) {
		flags := uintptr(mfString)
		if checked {
			flags |= mfChecked
		}
		p, _ := syscall.UTF16PtrFromString(label)
		procAppendMenuW.Call(menu, flags, id, uintptr(unsafe.Pointer(p)))
	}
	addSep := func() {
		procAppendMenuW.Call(menu, mfSeparator, 0, 0)
	}

	addItem(menuOpenStudio, "打开 JOVQO 输入法控制中心", false)
	addItem(menuWinLangSet, "打开 Windows 语言与输入法设置", false)
	addSep()
	langLabel := "切换语言：当前【中文】 (Shift)"
	if !cfg.ChineseMode {
		langLabel = "切换语言：当前【英文】 (Shift)"
	}
	addItem(menuToggleLang, langLabel, cfg.ChineseMode)
	addSep()
	addItem(menuModePinyin, "全拼 / 简拼", cfg.InputMode == config.ModePinyin)
	addItem(menuModeShuang, "双拼 ("+string(cfg.ShuangpinScheme)+")", cfg.InputMode == config.ModeShuangpin)
	addItem(menuModeWubi86, "五笔 86 版", cfg.InputMode == config.ModeWubi86)
	addItem(menuModeWubi98, "五笔 98 版", cfg.InputMode == config.ModeWubi98)
	addSep()
	addItem(menuHandwriting, "手写输入板 (Ctrl+Shift+H)", false)
	addItem(menuVoice, "语音输入 (Ctrl+Shift+M)", false)
	addItem(menuEmoji, "表情与颜文字 (Ctrl+Shift+E)", false)
	addItem(menuClipboard, "剪贴板历史 (Ctrl+Shift+V)", false)
	addSep()
	addItem(menuPrivacy, "隐私模式 · 零遥测 (Ctrl+Shift+P)", cfg.Privacy.PrivacyMode)
	addItem(menuAutoStart, "Windows 开机自启", cfg.AutoStartWindows)
	addSep()
	addItem(menuQuit, "退出 JOVQO 后台服务", false)

	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForegroundWindow.Call(hwnd)
	procTrackPopupMenu.Call(menu, tpmRightButton|tpmBottomAlign, uintptr(pt.X), uintptr(pt.Y), 0, hwnd, 0)
}

func (b *winBridge) handleTrayCommand(cmd uint32) {
	switch cmd {
	case menuOpenStudio:
		go b.OpenPanel("sandbox")
	case menuWinLangSet:
		_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", "ms-settings:regionlanguage").Start()
	case menuToggleLang:
		_ = b.deps.CfgMgr.Mutate(func(c *config.Config) { c.ChineseMode = !c.ChineseMode })
		b.addOrUpdateTrayIcon(nimModify)
	case menuModePinyin:
		_ = b.deps.CfgMgr.Mutate(func(c *config.Config) { c.InputMode = config.ModePinyin })
		b.addOrUpdateTrayIcon(nimModify)
	case menuModeShuang:
		_ = b.deps.CfgMgr.Mutate(func(c *config.Config) { c.InputMode = config.ModeShuangpin })
		b.addOrUpdateTrayIcon(nimModify)
	case menuModeWubi86:
		_ = b.deps.CfgMgr.Mutate(func(c *config.Config) { c.InputMode = config.ModeWubi86 })
		b.addOrUpdateTrayIcon(nimModify)
	case menuModeWubi98:
		_ = b.deps.CfgMgr.Mutate(func(c *config.Config) { c.InputMode = config.ModeWubi98 })
		b.addOrUpdateTrayIcon(nimModify)
	case menuHandwriting:
		go b.OpenPanel("handwriting")
	case menuVoice:
		go b.OpenPanel("voice")
	case menuEmoji:
		go b.OpenPanel("emoji")
	case menuClipboard:
		go b.OpenPanel("clipboard")
	case menuPrivacy:
		_ = b.deps.CfgMgr.Mutate(func(c *config.Config) { c.Privacy.PrivacyMode = !c.Privacy.PrivacyMode })
		b.addOrUpdateTrayIcon(nimModify)
	case menuAutoStart:
		cfg := b.deps.CfgMgr.Get()
		_ = b.SetAutoStart(!cfg.AutoStartWindows)
	case menuQuit:
		if b.deps.OnQuit != nil {
			go b.deps.OnQuit()
		}
		procPostQuitMessage.Call(0)
	}
}

func (b *winBridge) clipboardWatcherLoop() {
	lastSeq, _, _ := procGetClipboardSequenceNumber.Call()
	ticker := time.NewTicker(350 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-b.stopCh:
			return
		case <-ticker.C:
			seq, _, _ := procGetClipboardSequenceNumber.Call()
			if seq != lastSeq {
				lastSeq = seq
				if txt, ok := readWinClipboard(); ok && txt != "" {
					fg, _, _ := procGetForegroundWindow.Call()
					src := getWindowTitle(fg)
					if src == "" {
						src = "Windows 剪贴板"
					}
					b.deps.Clipboard.Record(txt, src, b.deps.CfgMgr.Get())
				}
			}
		}
	}
}

// InjectText queues text for native TSF insertion (ITfInsertAtSelection) in the active TSF document,
// without any SendInput keystroke simulation.
func (b *winBridge) InjectText(text string) error {
	if text == "" {
		return nil
	}
	b.ipc.EnqueueCommit(text)
	return nil
}

func (b *winBridge) CopyToClipboard(text string) error {
	writeWinClipboard(text)
	b.deps.Clipboard.Record(text, "JOVQO", b.deps.CfgMgr.Get())
	return nil
}

func (b *winBridge) OpenPanel(tab string) error {
	b.mu.RLock()
	url := b.uiURL
	b.mu.RUnlock()
	if url == "" {
		return nil
	}
	if tab != "" {
		url = fmt.Sprintf("%s#%s", url, tab)
	}

	edgeCandidates := []string{
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(os.Getenv("ProgramFiles"), "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(os.Getenv("ProgramFiles"), "Google", "Chrome", "Application", "chrome.exe"),
	}
	for _, bin := range edgeCandidates {
		if bin != "" {
			if _, err := os.Stat(bin); err == nil {
				cmd := exec.Command(bin, "--app="+url, "--window-size=1220,820")
				if err := cmd.Start(); err == nil {
					return nil
				}
			}
		}
	}
	return exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
}

// TriggerDictation opens Windows system speech settings without any SendInput simulation.
func (b *winBridge) TriggerDictation() error {
	return exec.Command("rundll32", "url.dll,FileProtocolHandler", "ms-settings:speech").Start()
}

func (b *winBridge) LiveState() IMEState {
	cfg := b.deps.CfgMgr.Get()
	_, active, lastCommit := b.ipc.Metrics()
	return IMEState{
		Platform:      runtime.GOOS + "/" + runtime.GOARCH,
		HookActive:    isTSFRegistered(),
		Enabled:       cfg.Enabled,
		ChineseMode:   cfg.ChineseMode,
		InputMode:     string(cfg.InputMode),
		PrivacyMode:   cfg.Privacy.PrivacyMode,
		LastCommitted: lastCommit,
		LastApp:       map[bool]string{true: "TSF 活跃客户端", false: "等待 Win+Space 切换至 JOVQO"}[active],
	}
}

func (b *winBridge) PlatformInfo() map[string]interface{} {
	reqs, active, _ := b.ipc.Metrics()
	registered := isTSFRegistered()
	return map[string]interface{}{
		"os":                  runtime.GOOS,
		"arch":                runtime.GOARCH,
		"tsf_architecture":    true,
		"tsf_registered":      registered,
		"tsf_ipc_pipe":        jovqoPipeName,
		"tsf_ipc_active":      active,
		"tsf_ipc_requests":    reqs,
		"native_candidate_ui": true,
		"note":                "Windows Text Services Framework (TSF) 系统级输入法引擎服务运行中（命名管道 IPC，零键盘钩子、零 SendInput 模拟）",
	}
}
