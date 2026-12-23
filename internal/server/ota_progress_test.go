package server

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"jovqo-ime/internal/config"
	"jovqo-ime/internal/ota"
)

// progressApp builds an App against a dummy release server. If
// blockDownload is set the package endpoint stalls after 1KB until the
// client disconnects, so cancel can be exercised mid-download.
func progressApp(t *testing.T, blockDownload bool) (http.Handler, string, chan struct{}) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("JOVQO-IME.exe")
	raw := make([]byte, 32<<10)
	_, _ = rand.New(rand.NewSource(7)).Read(raw)
	_, _ = w.Write(raw)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	pkg := buf.Bytes()
	sum := sha256.Sum256(pkg)
	shaBody := fmt.Sprintf("%s  JOVQO-IME-Windows-x64.zip\n", hex.EncodeToString(sum[:]))
	downloadStarted := make(chan struct{}, 1)
	release := make(chan struct{})

	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/K-Aviqo/jovqo-ime/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"tag_name": "v9.9.9", "body": "dummy",
			"assets": []map[string]string{
				{"name": "JOVQO-IME-Windows-x64.zip", "browser_download_url": srv.URL + "/dl/JOVQO-IME-Windows-x64.zip"},
				{"name": "JOVQO-IME-Windows-x64.zip.sha256", "browser_download_url": srv.URL + "/dl/JOVQO-IME-Windows-x64.zip.sha256"},
			},
		})
	})
	mux.HandleFunc("/dl/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".sha256") {
			_, _ = w.Write([]byte(shaBody))
			return
		}
		if blockDownload {
			w.Header().Set("Content-Length", fmt.Sprint(len(pkg)))
			_, _ = w.Write(pkg[:1024])
			if fl, ok := w.(http.Flusher); ok {
				fl.Flush()
			}
			select {
			case downloadStarted <- struct{}{}:
			default:
			}
			select {
			case <-r.Context().Done():
			case <-release:
			}
			return
		}
		_, _ = w.Write(pkg)
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(release) }) // LIFO: unblock handler before Close

	cfgMgr, err := config.NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	install := t.TempDir()
	if err := os.WriteFile(filepath.Join(install, "JOVQO-IME.exe"), []byte("OLD-EXE"), 0o644); err != nil {
		t.Fatal(err)
	}
	app := &App{
		CfgMgr:     cfgMgr,
		OTAClient:  &ota.Client{APIURL: srv.URL + "/repos/K-Aviqo/jovqo-ime/releases/latest"},
		InstallDir: install,
	}
	return app.Handler(), install, downloadStarted
}

func getProgress(t *testing.T, h http.Handler) ota.Progress {
	t.Helper()
	rec := doReq(t, h, http.MethodGet, "/api/ota/progress", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("progress HTTP %d: %s", rec.Code, rec.Body.String())
	}
	var p ota.Progress
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestOTAProgressEndpointsDoneFlow(t *testing.T) {
	h, _, _ := progressApp(t, false)
	if p := getProgress(t, h); p.Stage != ota.StageIdle {
		t.Fatalf("initial stage = %s, want idle", p.Stage)
	}
	if rec := doReq(t, h, http.MethodPost, "/api/ota/cancel", map[string]interface{}{}); rec.Code != http.StatusConflict {
		t.Fatalf("cancel while idle HTTP %d, want 409", rec.Code)
	}
	rec := doReq(t, h, http.MethodPost, "/api/ota/apply", map[string]bool{"confirmed": true})
	if rec.Code != http.StatusOK {
		t.Fatalf("apply HTTP %d: %s", rec.Code, rec.Body.String())
	}
	p := getProgress(t, h)
	if p.Stage != ota.StageDone || p.Percent != 100 || p.Version != "9.9.9" || p.Cancellable {
		t.Fatalf("final progress wrong: %+v", p)
	}
	if rec := doReq(t, h, http.MethodPost, "/api/ota/cancel", map[string]interface{}{}); rec.Code != http.StatusConflict {
		t.Fatalf("cancel after done HTTP %d, want 409", rec.Code)
	}
	t.Logf("progress after apply: %+v", p)
}

func TestOTAProgressCancelMidDownload(t *testing.T) {
	h, install, started := progressApp(t, true)
	applyDone := make(chan int, 1)
	go func() {
		rec := doReq(t, h, http.MethodPost, "/api/ota/apply", map[string]bool{"confirmed": true})
		applyDone <- rec.Code
	}()
	<-started
	// Poll until the tracker reports a cancellable download.
	deadline := time.Now().Add(5 * time.Second)
	for {
		p := getProgress(t, h)
		if p.Stage == ota.StageDownloading && p.Cancellable && p.Total > 0 && p.Downloaded > 0 {
			t.Logf("mid-download progress: %+v", p)
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("never reached downloading stage, last=%+v", p)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if rec := doReq(t, h, http.MethodPost, "/api/ota/cancel", map[string]interface{}{}); rec.Code != http.StatusOK {
		t.Fatalf("cancel HTTP %d: %s", rec.Code, rec.Body.String())
	}
	select {
	case code := <-applyDone:
		if code != http.StatusConflict {
			t.Fatalf("cancelled apply HTTP %d, want 409", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("apply did not return after cancel")
	}
	if p := getProgress(t, h); p.Stage != ota.StageCancelled {
		t.Fatalf("stage after cancel = %s, want cancelled (%+v)", p.Stage, p)
	}
	if b, _ := os.ReadFile(filepath.Join(install, "JOVQO-IME.exe")); string(b) != "OLD-EXE" {
		t.Fatalf("install touched by cancelled update: %q", b)
	}
}
