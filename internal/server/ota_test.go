package server

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"jovqo-ime/internal/config"
	"jovqo-ime/internal/ota"
)

// Dummy end-to-end OTA through the real HTTP routes: a loopback fake
// GitHub Releases server publishes v9.9.9; the control-center API must
// report it, refuse unconfirmed apply, then download+verify+replace
// dummy install files after confirmation.
func TestOTAEndpointsDummyFlow(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range map[string]string{
		"JOVQO-IME.exe":     "NEW-EXE-v9.9.9",
		"JOVQO-TSF-x64.dll": "NEW-DLL64",
	} {
		w, _ := zw.Create(name)
		_, _ = w.Write([]byte(content))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	pkg := buf.Bytes()
	sum := sha256.Sum256(pkg)
	shaBody := fmt.Sprintf("%s  JOVQO-IME-Windows-x64.zip\n", hex.EncodeToString(sum[:]))

	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/K-Aviqo/jovqo-ime/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"tag_name": "v9.9.9",
			"body":     "dummy 更新日志（测试用）",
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
		_, _ = w.Write(pkg)
	})
	srv = httptest.NewServer(mux)
	defer srv.Close()

	cfgMgr, err := config.NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	install := t.TempDir()
	for name, content := range map[string]string{
		"JOVQO-IME.exe": "OLD-EXE", "JOVQO-TSF-x64.dll": "OLD-DLL64",
	} {
		if err := os.WriteFile(filepath.Join(install, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	app := &App{
		CfgMgr:     cfgMgr,
		OTAClient:  &ota.Client{APIURL: srv.URL + "/repos/K-Aviqo/jovqo-ime/releases/latest"},
		InstallDir: install, // dummy install: direct replace in-process
	}
	h := app.Handler()

	// Check reports the dummy update against the real config.Version.
	rec := doReq(t, h, http.MethodPost, "/api/ota/check", map[string]interface{}{})
	if rec.Code != http.StatusOK {
		t.Fatalf("check HTTP %d: %s", rec.Code, rec.Body.String())
	}
	var check ota.Result
	if err := json.Unmarshal(rec.Body.Bytes(), &check); err != nil {
		t.Fatal(err)
	}
	t.Logf("POST /api/ota/check -> status=%s current=%s latest=%s updatable=%v",
		check.Status, check.CurrentVersion, check.LatestVersion, check.Updatable)
	if check.Status != ota.StatusUpdate || check.LatestVersion != "9.9.9" || !check.Updatable {
		t.Fatalf("unexpected check result %+v", check)
	}
	if check.CurrentVersion != config.Version {
		t.Fatalf("current version %q != config.Version %q", check.CurrentVersion, config.Version)
	}

	// Unconfirmed apply is refused and changes nothing.
	rec = doReq(t, h, http.MethodPost, "/api/ota/apply", map[string]bool{"confirmed": false})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unconfirmed apply HTTP %d: %s", rec.Code, rec.Body.String())
	}
	if b, _ := os.ReadFile(filepath.Join(install, "JOVQO-IME.exe")); string(b) != "OLD-EXE" {
		t.Fatalf("unconfirmed apply changed exe: %q", b)
	}
	t.Log("POST /api/ota/apply confirmed=false refused, install untouched")

	// Confirmed apply downloads, verifies, backs up and replaces.
	rec = doReq(t, h, http.MethodPost, "/api/ota/apply", map[string]bool{"confirmed": true})
	if rec.Code != http.StatusOK {
		t.Fatalf("apply HTTP %d: %s", rec.Code, rec.Body.String())
	}
	var out struct {
		OK    bool             `json:"ok"`
		Apply *ota.ApplyResult `json:"apply"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	t.Logf("POST /api/ota/apply confirmed=true -> ok=%v replaced=%v suffix=%s",
		out.OK, out.Apply.Replaced, out.Apply.BackupSuffix)
	if !out.OK || out.Apply == nil || !out.Apply.Replaced {
		t.Fatalf("unexpected apply result %s", rec.Body.String())
	}
	if b, _ := os.ReadFile(filepath.Join(install, "JOVQO-IME.exe")); string(b) != "NEW-EXE-v9.9.9" {
		t.Fatalf("exe not replaced: %q", b)
	}
	backup := filepath.Join(install, "JOVQO-IME.exe"+out.Apply.BackupSuffix)
	if b, _ := os.ReadFile(backup); string(b) != "OLD-EXE" {
		t.Fatalf("backup wrong: %q", b)
	}
	t.Log("dummy install replaced via API, backup holds old exe")
}
