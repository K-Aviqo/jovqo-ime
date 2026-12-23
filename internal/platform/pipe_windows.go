//go:build windows

package platform

import (
	"bufio"
	"log"
	"os"
	"syscall"
	"time"
	"unsafe"
)

const jovqoPipeName = `\\.\pipe\JOVQO_IME_IPC`

// AppContainer-compatible SDDL: grants Read/Write to Everyone (WD) and All Application Packages (AC)
// at Low Mandatory Integrity (LW) so Win11 Notepad, Edge, Settings, and UWP apps can connect to JOVQO TSF IPC.
const jovqoPipeSDDL = `D:(A;;GRGW;;;WD)(A;;GRGW;;;AC)S:(ML;;NW;;;LW)`

type pipeServer struct {
	handler *IPCHandler
	stopCh  chan struct{}
}

func newPipeServer(handler *IPCHandler, stopCh chan struct{}) *pipeServer {
	return &pipeServer{handler: handler, stopCh: stopCh}
}

func (ps *pipeServer) serve() {
	pipePathPtr, _ := syscall.UTF16PtrFromString(jovqoPipeName)
	sddlPtr, _ := syscall.UTF16PtrFromString(jovqoPipeSDDL)

	var sd uintptr
	okSD, _, _ := procConvertStringSecurityDescriptorToSecurityDescriptorW.Call(
		uintptr(unsafe.Pointer(sddlPtr)),
		sddlRevision1,
		uintptr(unsafe.Pointer(&sd)),
		0,
	)
	if okSD != 0 && sd != 0 {
		defer procLocalFree.Call(sd)
	}

	var sa *securityAttributes
	if sd != 0 {
		sa = &securityAttributes{
			NLength:              uint32(unsafe.Sizeof(securityAttributes{})),
			LpSecurityDescriptor: sd,
			BInheritHandle:       0,
		}
	}

	for {
		select {
		case <-ps.stopCh:
			return
		default:
		}

		var saPtr uintptr
		if sa != nil {
			saPtr = uintptr(unsafe.Pointer(sa))
		}

		hPipe, _, err := procCreateNamedPipeW.Call(
			uintptr(unsafe.Pointer(pipePathPtr)),
			pipeAccessDuplex,
			pipeTypeByte|pipeReadmodeByte|pipeWait,
			pipeUnlimitedInstances,
			65536,
			65536,
			0,
			saPtr,
		)
		if syscall.Handle(hPipe) == syscall.InvalidHandle || hPipe == 0 {
			log.Printf("[JOVQO TSF IPC] CreateNamedPipeW failed: %v", err)
			time.Sleep(500 * time.Millisecond)
			continue
		}

		connected, _, connErr := procConnectNamedPipe.Call(hPipe, 0)
		if connected == 0 && connErr != syscall.Errno(errorPipeConnected) {
			_ = syscall.CloseHandle(syscall.Handle(hPipe))
			select {
			case <-ps.stopCh:
				return
			default:
				continue
			}
		}

		go ps.handleClient(syscall.Handle(hPipe))
	}
}

func (ps *pipeServer) handleClient(h syscall.Handle) {
	defer func() {
		procFlushFileBuffers.Call(uintptr(h))
		procDisconnectNamedPipe.Call(uintptr(h))
		_ = syscall.CloseHandle(h)
	}()

	f := os.NewFile(uintptr(h), jovqoPipeName)
	sc := bufio.NewScanner(f)
	buf := make([]byte, 0, 16*1024)
	sc.Buffer(buf, 256*1024)

	if sc.Scan() {
		line := sc.Text()
		resp := ps.handler.HandleLine(line) + "\n"
		_, _ = f.Write([]byte(resp))
	}
}
