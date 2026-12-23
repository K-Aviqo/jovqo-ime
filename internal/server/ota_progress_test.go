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
	return progressAppInstall(t, blockDownload, "")
}

// progressAppInstall is progressApp with an explicit install dir
// ("" = fresh temp dir containing a dummy old exe).
func progressAppInstall(t *testing.T, blockDownload bool, installDir string) (http.Handler, string, chan struct{}) {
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
	install := installDir
	if install == "" {
		install = t.TempDir()
		if err := os.WriteFile(filepath.Join(install, "JOVQO-IME.exe"), []byte("OLD-EXE"), 0o644); err != nil {
			t.Fatal(err)
		}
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
	rec := doReq(t, h, http.MethodPost, "/api/ota/cancel", map[string]interface{}{})
	if rec.Code != http.StatusOK {
		t.Fatalf("cancel HTTP %d: %s", rec.Code, rec.Body.String())
	}
	// The cancel response itself must already show cancelling (the
	// stage transition to cancelled is asynchronous), so the UI can
	// disable the button and label it without waiting for a poll.
	var cancelOut struct {
		OK       bool         `json:"ok"`
		Progress ota.Progress `json:"progress"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &cancelOut); err != nil {
		t.Fatal(err)
	}
	if !cancelOut.OK || !cancelOut.Progress.Cancelling || cancelOut.Progress.Cancellable {
		t.Fatalf("cancel response does not show cancelling: %+v", cancelOut.Progress)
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

// A failed apply (here: install dir is a plain file, so staging the
// replacement fails after a verified download) must end in an
// explicit terminal failed snapshot, and the error response itself
// must carry that snapshot — the UI must never be left polling a
// frozen installing card or guessing from a bare error string.
func TestOTAApplyFailureReportsTerminalProgress(t *testing.T) {
	installFile := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(installFile, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	h, _, _ := progressAppInstall(t, false, installFile)
	rec := doReq(t, h, http.MethodPost, "/api/ota/apply", map[string]bool{"confirmed": true})
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("apply HTTP %d, want 500: %s", rec.Code, rec.Body.String())
	}
	var out struct {
		OK       bool         `json:"ok"`
		Error    string       `json:"error"`
		Progress ota.Progress `json:"progress"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.OK || out.Error == "" || out.Progress.Stage != ota.StageFailed || out.Progress.Cancellable {
		t.Fatalf("failure response wrong: %+v", out)
	}
	if p := getProgress(t, h); p.Stage != ota.StageFailed || p.Seq < out.Progress.Seq {
		t.Fatalf("tracker not terminal failed after apply error: %+v", p)
	}
	// Cancel after failure is refused and touches nothing.
	if rec := doReq(t, h, http.MethodPost, "/api/ota/cancel", map[string]interface{}{}); rec.Code != http.StatusConflict {
		t.Fatalf("cancel after failure HTTP %d, want 409", rec.Code)
	}
}
