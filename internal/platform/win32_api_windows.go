//go:build windows

package platform

import (
	"math"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	advapi32 = syscall.NewLazyDLL("advapi32.dll")

	// user32
	procSetProcessDpiAwarenessContext = user32.NewProc("SetProcessDpiAwarenessContext")
	procGetMessageW                   = user32.NewProc("GetMessageW")
	procTranslateMessage              = user32.NewProc("TranslateMessage")
	procDispatchMessageW              = user32.NewProc("DispatchMessageW")
	procPostMessageW                  = user32.NewProc("PostMessageW")
	procPostQuitMessage               = user32.NewProc("PostQuitMessage")
	procDefWindowProcW                = user32.NewProc("DefWindowProcW")
	procRegisterClassExW              = user32.NewProc("RegisterClassExW")
	procCreateWindowExW               = user32.NewProc("CreateWindowExW")
	procDestroyWindow                 = user32.NewProc("DestroyWindow")
	procSetForegroundWindow           = user32.NewProc("SetForegroundWindow")
	procGetForegroundWindow           = user32.NewProc("GetForegroundWindow")
	procGetWindowTextW                = user32.NewProc("GetWindowTextW")
	procGetCursorPos                  = user32.NewProc("GetCursorPos")
	procCreatePopupMenu               = user32.NewProc("CreatePopupMenu")
	procAppendMenuW                   = user32.NewProc("AppendMenuW")
	procTrackPopupMenu                = user32.NewProc("TrackPopupMenu")
	procDestroyMenu                   = user32.NewProc("DestroyMenu")
	procOpenClipboard                 = user32.NewProc("OpenClipboard")
	procCloseClipboard                = user32.NewProc("CloseClipboard")
	procEmptyClipboard                = user32.NewProc("EmptyClipboard")
	procGetClipboardData              = user32.NewProc("GetClipboardData")
	procSetClipboardData              = user32.NewProc("SetClipboardData")
	procGetClipboardSequenceNumber    = user32.NewProc("GetClipboardSequenceNumber")
	procCreateIconIndirect            = user32.NewProc("CreateIconIndirect")

	// kernel32 (Named Pipe + Global Memory + Process)
	procGetModuleHandleW      = kernel32.NewProc("GetModuleHandleW")
	procGlobalAlloc           = kernel32.NewProc("GlobalAlloc")
	procGlobalLock            = kernel32.NewProc("GlobalLock")
	procGlobalUnlock          = kernel32.NewProc("GlobalUnlock")
	procLocalFree             = kernel32.NewProc("LocalFree")
	procCreateNamedPipeW      = kernel32.NewProc("CreateNamedPipeW")
	procConnectNamedPipe      = kernel32.NewProc("ConnectNamedPipe")
	procDisconnectNamedPipe   = kernel32.NewProc("DisconnectNamedPipe")
	procFlushFileBuffers      = kernel32.NewProc("FlushFileBuffers")

	// gdi32
	procCreateBitmap = gdi32.NewProc("CreateBitmap")
	procDeleteObject = gdi32.NewProc("DeleteObject")

	// shell32
	procShellNotifyIconW = shell32.NewProc("Shell_NotifyIconW")

	// advapi32 (Registry + AppContainer SDDL Security Descriptor)
	procRegOpenKeyExW                                   = advapi32.NewProc("RegOpenKeyExW")
	procRegSetValueExW                                  = advapi32.NewProc("RegSetValueExW")
	procRegDeleteValueW                                 = advapi32.NewProc("RegDeleteValueW")
	procRegCloseKey                                     = advapi32.NewProc("RegCloseKey")
	procConvertStringSecurityDescriptorToSecurityDescriptorW = advapi32.NewProc("ConvertStringSecurityDescriptorToSecurityDescriptorW")
)

const (
	wmDestroy      = 0x0002
	wmCommand      = 0x0111
	wmLButtonUp    = 0x0202
	wmRButtonUp    = 0x0205
	wmApp          = 0x8000
	wmTrayCallback = wmApp + 1
	wmUpdateTray   = wmApp + 3

	wsPopup        = 0x80000000
	wsExToolWindow = 0x00000080

	cfUnicodeText = 13
	gmemMoveable  = 0x0002

	nimAdd     = 0x00000000
	nimModify  = 0x00000001
	nimDelete  = 0x00000002
	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004

	mfString    = 0x00000000
	mfChecked   = 0x00000008
	mfSeparator = 0x00000800

	tpmRightButton = 0x0002
	tpmBottomAlign = 0x0020

	hkeyClassesRoot = 0x80000000
	hkeyCurrentUser = 0x80000001
	keyRead         = 0x20019
	keySetValue     = 0x0002
	regSZ           = 1

	pipeAccessDuplex       = 0x00000003
	pipeTypeByte           = 0x00000000
	pipeReadmodeByte       = 0x00000000
	pipeWait               = 0x00000000
	pipeUnlimitedInstances = 255
	errorPipeConnected     = 535
	sddlRevision1          = 1
)

type point struct {
	X int32
	Y int32
}

type msg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
}

type wndClassExW struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

type iconInfo struct {
	FIcon    int32
	XHotspot uint32
	YHotspot uint32
	HbmMask  uintptr
	HbmColor uintptr
}

type notifyIconDataW struct {
	CbSize           uint32
	HWnd             uintptr
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            uintptr
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         [16]byte
	HBalloonIcon     uintptr
}

type securityAttributes struct {
	NLength              uint32
	LpSecurityDescriptor uintptr
	BInheritHandle       int32
}

// rawPtr converts a non-Go OS-allocated memory address (e.g. GlobalLock) to unsafe.Pointer safely.
//
//go:nosplit
func rawPtr(addr uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&addr))
}

func getWindowTitle(hwnd uintptr) string {
	if hwnd == 0 {
		return ""
	}
	var buf [256]uint16
	n, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:n])
}

func readWinClipboard() (string, bool) {
	ok, _, _ := procOpenClipboard.Call(0)
	if ok == 0 {
		return "", false
	}
	defer procCloseClipboard.Call()
	hMem, _, _ := procGetClipboardData.Call(cfUnicodeText)
	if hMem == 0 {
		return "", false
	}
	ptr, _, _ := procGlobalLock.Call(hMem)
	if ptr == 0 {
		return "", false
	}
	defer procGlobalUnlock.Call(hMem)

	base := rawPtr(ptr)
	u16 := make([]uint16, 0, 256)
	for i := uintptr(0); i < 65536; i++ {
		ch := *(*uint16)(unsafe.Add(base, i*2))
		if ch == 0 {
			break
		}
		u16 = append(u16, ch)
	}
	return string(utf16.Decode(u16)), true
}

func writeWinClipboard(text string) bool {
	ok, _, _ := procOpenClipboard.Call(0)
	if ok == 0 {
		return false
	}
	defer procCloseClipboard.Call()
	procEmptyClipboard.Call()

	u16 := utf16.Encode([]rune(text))
	u16 = append(u16, 0)
	byteLen := uintptr(len(u16) * 2)
	hMem, _, _ := procGlobalAlloc.Call(gmemMoveable, byteLen)
	if hMem == 0 {
		return false
	}
	ptr, _, _ := procGlobalLock.Call(hMem)
	if ptr == 0 {
		return false
	}
	dst := unsafe.Slice((*uint16)(rawPtr(ptr)), len(u16))
	copy(dst, u16)
	procGlobalUnlock.Call(hMem)
	r, _, _ := procSetClipboardData.Call(cfUnicodeText, hMem)
	return r != 0
}

// isTSFRegistered checks HKCR\CLSID\{8B5E42C1-9F3A-4E7D-A218-6C9F1A04E7B2}\InprocServer32.
func isTSFRegistered() bool {
	path, _ := syscall.UTF16PtrFromString(`CLSID\{8B5E42C1-9F3A-4E7D-A218-6C9F1A04E7B2}\InprocServer32`)
	var hKey uintptr
	r, _, _ := procRegOpenKeyExW.Call(hkeyClassesRoot, uintptr(unsafe.Pointer(path)), 0, keyRead, uintptr(unsafe.Pointer(&hKey)))
	if r == 0 && hKey != 0 {
		procRegCloseKey.Call(hKey)
		return true
	}
	return false
}

// createPineGoldTrayIcon generates a crisp 32x32 Deep Pine Green + Gold HICON for the Windows System Tray.
func createPineGoldTrayIcon() uintptr {
	const sz = 32
	colorBits := make([]byte, sz*sz*4)
	maskBits := make([]byte, sz*sz/8)

	cx, cy := 15.5, 15.5
	for y := 0; y < sz; y++ {
		for x := 0; x < sz; x++ {
			dx := math.Abs(float64(x)-cx) - 8.5
			dy := math.Abs(float64(y)-cy) - 8.5
			d := math.Hypot(math.Max(dx, 0), math.Max(dy, 0)) + math.Min(math.Max(dx, dy), 0) - 6.0
			idx := (y*sz + x) * 4
			if d > 0.5 {
				maskBits[y*(sz/8)+x/8] |= byte(0x80 >> (x % 8))
				continue
			}
			r, g, b := byte(12), byte(45), byte(33)
			if d > -2.0 {
				r, g, b = 218, 180, 62
			} else if (y >= 8 && y <= 10 && x >= 11 && x <= 21) ||
				(x >= 16 && x <= 18 && y >= 10 && y <= 21) ||
				(y >= 20 && y <= 23 && x >= 11 && x <= 18) ||
				(x >= 10 && x <= 12 && y >= 18 && y <= 22) {
				r, g, b = 248, 222, 136
			}
			colorBits[idx+0] = b
			colorBits[idx+1] = g
			colorBits[idx+2] = r
			colorBits[idx+3] = 255
		}
	}

	hColor, _, _ := procCreateBitmap.Call(sz, sz, 1, 32, uintptr(unsafe.Pointer(&colorBits[0])))
	hMask, _, _ := procCreateBitmap.Call(sz, sz, 1, 1, uintptr(unsafe.Pointer(&maskBits[0])))
	if hColor == 0 || hMask == 0 {
		return 0
	}
	defer procDeleteObject.Call(hColor)
	defer procDeleteObject.Call(hMask)

	ii := iconInfo{FIcon: 1, HbmMask: hMask, HbmColor: hColor}
	hIcon, _, _ := procCreateIconIndirect.Call(uintptr(unsafe.Pointer(&ii)))
	return hIcon
}
