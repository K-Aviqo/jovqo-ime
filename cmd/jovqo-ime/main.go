package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"jovqo-ime/internal/config"
	"jovqo-ime/internal/data"
	"jovqo-ime/internal/engine"
	"jovqo-ime/internal/modules"
	"jovqo-ime/internal/ota"
	"jovqo-ime/internal/platform"
	"jovqo-ime/internal/server"
)

func resolveDataDir() string {
	// Portable mode: if a "data" folder exists next to the executable, store all data there!
	if exe, err := os.Executable(); err == nil {
		portable := filepath.Join(filepath.Dir(exe), "data")
		if st, err := os.Stat(portable); err == nil && st.IsDir() {
			return portable
		}
	}
	if cfgDir, err := os.UserConfigDir(); err == nil && cfgDir != "" {
		return filepath.Join(cfgDir, "JOVQO-IME")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".jovqo-ime")
}

func main() {
	portFlag := flag.Int("port", config.DefaultPort, "Local loopback HTTP port")
	minimized := flag.Bool("minimized", false, "Start minimized to system tray without opening studio window")
	noBrowser := flag.Bool("no-browser", false, "Do not auto-launch studio UI window")
	dataDirFlag := flag.String("data-dir", "", "Custom data directory")
	flag.Parse()

	dataDir := *dataDirFlag
	if dataDir == "" {
		dataDir = resolveDataDir()
	}

	t0 := time.Now()
	cfgMgr, err := config.NewManager(dataDir)
	if err != nil {
		log.Fatalf("[JOVQO] 初始化配置目录失败: %v", err)
	}

	ds, err := data.LoadAll()
	if err != nil {
		log.Fatalf("[JOVQO] 加载内置词库失败: %v", err)
	}

	eng, err := engine.NewEngine(ds, dataDir)
	if err != nil {
		log.Fatalf("[JOVQO] 初始化输入引擎失败: %v", err)
	}

	privacy := modules.NewPrivacyGuard()
	cloud := modules.NewCloudLexicon(ds, privacy)
	eng.SetCloudQuerier(cloud)
	dictMgr := modules.StartDictUpdater(cfgMgr, eng, dataDir)

	handwriting := modules.NewHandwritingRecognizer(ds.StrokeEntries)
	clipboard := modules.NewClipboardManager(dataDir)
	syncMgr := modules.NewSyncManager(cfgMgr, eng, privacy)
	emojiCat := modules.NewEmojiCatalog(ds)
	voiceProc := modules.NewVoiceProcessor(privacy)

	quitCh := make(chan struct{}, 1)
	triggerQuit := func() {
		select {
		case quitCh <- struct{}{}:
		default:
		}
	}

	bridge := platform.NewBridge(platform.Deps{
		CfgMgr:    cfgMgr,
		Engine:    eng,
		Clipboard: clipboard,
		Privacy:   privacy,
		OnQuit:    triggerQuit,
	})

	// Best-effort cleanup of OTA leftovers (renamed-aside TSF DLLs that
	// were still loaded during the last update, stale staging dirs).
	if exe, err := os.Executable(); err == nil {
		if n := ota.CleanupOld(filepath.Dir(exe)); n > 0 {
			log.Printf("[JOVQO] 已清理 %d 个 OTA 更新残留文件", n)
		}
	}

	app := &server.App{
		CfgMgr:      cfgMgr,
		Engine:      eng,
		DictMgr:     dictMgr,
		Handwriting: handwriting,
		Clipboard:   clipboard,
		Cloud:       cloud,
		Sync:        syncMgr,
		Emoji:       emojiCat,
		Voice:       voiceProc,
		Privacy:     privacy,
		Bridge:      bridge,
		OnQuit:      triggerQuit,
	}

	// Bind strictly to 127.0.0.1 (never LAN-exposed)
	var ln net.Listener
	chosenPort := *portFlag
	for p := *portFlag; p < *portFlag+20; p++ {
		l, lerr := net.Listen("tcp", server.ListenAddress(p))
		if lerr == nil {
			ln = l
			chosenPort = p
			break
		}
	}
	if ln == nil {
		log.Fatalf("[JOVQO] 无法绑定本地回环端口 %d", *portFlag)
	}

	uiURL := fmt.Sprintf("http://127.0.0.1:%d/", chosenPort)
	httpSrv := &http.Server{
		Handler:           app.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		if err := httpSrv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Printf("[JOVQO] HTTP 服务错误: %v", err)
		}
	}()

	if err := bridge.Start(uiURL); err != nil {
		log.Printf("[JOVQO] 平台桥接启动警告: %v", err)
	}

	log.Printf("[JOVQO] %s v%s (作者: %s) 已就绪 (%dms) | 本地控制台: %s | 零遥测模式: ON",
		config.AppName, config.Version, config.AuthorName, time.Since(t0).Milliseconds(), uiURL)

	if !*minimized && !*noBrowser && runtime.GOOS == "windows" {
		go func() {
			time.Sleep(250 * time.Millisecond)
			_ = bridge.OpenPanel("sandbox")
		}()
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)

	select {
	case <-sigCh:
	case <-quitCh:
	}

	bridge.Stop()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(ctx)
}
