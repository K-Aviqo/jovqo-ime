package ota

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// dummyRelease serves fake legacy-JSON release metadata + asset downloads on
// loopback, mirroring the real response shape.
type dummyRelease struct {
	tag       string
	pkg       []byte
	shaBody   string // "" = do not publish a .sha256 asset
	status    int    // metadata status override (0 = 200)
	assetName string
}

func (d *dummyRelease) server(t *testing.T) (*httptest.Server, *Client) {
	t.Helper()
	if d.assetName == "" {
		d.assetName = "JOVQO-IME-Windows-x64.zip"
	}
	mux := http.NewServeMux()
	var srv *httptest.Server
	mux.HandleFunc("/repos/K-Aviqo/jovqo-ime/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		if d.status != 0 {
			w.WriteHeader(d.status)
			return
		}
		assets := []map[string]string{
			{"name": d.assetName, "browser_download_url": srv.URL + "/dl/" + d.assetName},
			{"name": "JOVQO-IME-Source.zip", "browser_download_url": srv.URL + "/dl/JOVQO-IME-Source.zip"},
		}
		if d.shaBody != "" {
			assets = append(assets, map[string]string{
				"name":                 d.assetName + ".sha256",
				"browser_download_url": srv.URL + "/dl/" + d.assetName + ".sha256",
			})
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"tag_name":     d.tag,
			"body":         "dummy 更新日志：候选框修复（测试用，非真实发布）",
			"draft":        false,
			"prerelease":   false,
			"published_at": "2026-12-23T00:00:00Z",
			"assets":       assets,
		})
	})
	mux.HandleFunc("/dl/", func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, ".sha256"):
			_, _ = w.Write([]byte(d.shaBody))
		case strings.HasSuffix(r.URL.Path, d.assetName):
			_, _ = w.Write(d.pkg)
		default:
			http.NotFound(w, r)
		}
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, &Client{APIURL: srv.URL + "/repos/K-Aviqo/jovqo-ime/releases/latest"}
}

func makePkg(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func sha256Hex(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func writeInstall(t *testing.T, dir string) {
	t.Helper()
	for name, content := range map[string]string{
		"JOVQO-IME.exe":     "OLD-EXE-v1.1.0",
		"JOVQO-TSF-x64.dll": "OLD-DLL64",
		"JOVQO-TSF-x86.dll": "OLD-DLL86",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(b)
}

// Full dummy flow: check finds v9.9.9 -> unconfirmed apply refused ->
// confirmed download verifies -> backup + replace dummy files.
func TestDummyUpdateFlow(t *testing.T) {
	pkg := makePkg(t, map[string]string{
		"JOVQO-IME.exe":     "NEW-EXE-v9.9.9",
		"JOVQO-TSF-x64.dll": "NEW-DLL64",
		"JOVQO-TSF-x86.dll": "NEW-DLL86",
		"evil.txt":          "must never be installed",
	})
	d := &dummyRelease{tag: "v9.9.9", pkg: pkg}
	d.shaBody = fmt.Sprintf("%s  %s\n", sha256Hex(pkg), "JOVQO-IME-Windows-x64.zip")
	_, client := d.server(t)

	res := client.CheckLatestContext(t.Context(), "1.1.0")
	t.Logf("check: status=%s latest=%s updatable=%v asset=%s notes=%q",
		res.Status, res.LatestVersion, res.Updatable, res.AssetName, res.Notes)
	if res.Status != StatusUpdate || res.LatestVersion != "9.9.9" || !res.Updatable {
		t.Fatalf("expected updatable v9.9.9 update, got %+v", res)
	}
	if res.DownloadURL == "" || res.SHA256URL == "" || res.Notes == "" {
		t.Fatalf("missing download/sha/notes: %+v", res)
	}

	install := t.TempDir()
	writeInstall(t, install)
	downloadDir := t.TempDir()

	// Unconfirmed apply must refuse and touch nothing.
	if _, err := Apply(ApplyOptions{Confirmed: false, StagedPath: "whatever.zip", InstallDir: install}); !errors.Is(err, ErrNotConfirmed) {
		t.Fatalf("unconfirmed apply: want ErrNotConfirmed, got %v", err)
	}
	if got := readFile(t, filepath.Join(install, "JOVQO-IME.exe")); got != "OLD-EXE-v1.1.0" {
		t.Fatalf("unconfirmed apply changed exe: %q", got)
	}
	t.Log("unconfirmed apply refused, install untouched")

	staged, err := client.DownloadVerifiedContext(t.Context(), res, downloadDir)
	if err != nil {
		t.Fatalf("DownloadVerified: %v", err)
	}
	t.Logf("download verified: %s", staged)

	fixed := func() time.Time { return time.Date(2026, 12, 23, 7, 0, 0, 0, time.Local) }
	applied, err := Apply(ApplyOptions{
		Confirmed: true, StagedPath: staged, InstallDir: install, Now: fixed,
	})
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	t.Logf("apply: replaced=%v suffix=%s files=%d msg=%s",
		applied.Replaced, applied.BackupSuffix, len(applied.Files), applied.Message)
	if !applied.Replaced || len(applied.Files) != 3 {
		t.Fatalf("expected 3 replaced files, got %+v", applied)
	}
	for name, want := range map[string]string{
		"JOVQO-IME.exe":     "NEW-EXE-v9.9.9",
		"JOVQO-TSF-x64.dll": "NEW-DLL64",
		"JOVQO-TSF-x86.dll": "NEW-DLL86",
	} {
		if got := readFile(t, filepath.Join(install, name)); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	for name, want := range map[string]string{
		"JOVQO-IME.exe":     "OLD-EXE-v1.1.0",
		"JOVQO-TSF-x64.dll": "OLD-DLL64",
	} {
		backup := filepath.Join(install, name+applied.BackupSuffix)
		if got := readFile(t, backup); got != want {
			t.Errorf("backup %s = %q, want %q", backup, got, want)
		}
	}
	if _, err := os.Stat(filepath.Join(install, "evil.txt")); !os.IsNotExist(err) {
		t.Errorf("non-whitelisted evil.txt was installed")
	}
	t.Log("backup + replace OK, non-whitelisted file ignored")

	// Manual recovery path restores the backups.
	if err := RestoreBackups(install, applied.BackupSuffix); err != nil {
		t.Fatalf("RestoreBackups: %v", err)
	}
	if got := readFile(t, filepath.Join(install, "JOVQO-IME.exe")); got != "OLD-EXE-v1.1.0" {
		t.Fatalf("after restore exe = %q", got)
	}
	t.Log("RestoreBackups OK")
}

// Deferred (Windows) mode: script is generated with wait/backup/
// rename-aside/replace/restart/rollback, files not yet replaced.
func TestDeferredScriptGeneration(t *testing.T) {
	pkg := makePkg(t, map[string]string{
		"JOVQO-IME.exe":     "NEW-EXE",
		"JOVQO-TSF-x64.dll": "NEW-DLL64",
	})
	staged := filepath.Join(t.TempDir(), "JOVQO-IME-Windows-x64.zip")
	if err := os.WriteFile(staged, pkg, 0o644); err != nil {
		t.Fatal(err)
	}
	install := t.TempDir()
	writeInstall(t, install)

	res, err := Apply(ApplyOptions{Confirmed: true, StagedPath: staged, InstallDir: install, DeferToScript: true})
	if err != nil {
		t.Fatalf("Apply deferred: %v", err)
	}
	if !res.Deferred || res.Replaced || res.ScriptPath == "" {
		t.Fatalf("expected deferred script, got %+v", res)
	}
	if got := readFile(t, filepath.Join(install, "JOVQO-IME.exe")); got != "OLD-EXE-v1.1.0" {
		t.Fatalf("deferred apply replaced exe early: %q", got)
	}
	script := readFile(t, res.ScriptPath)
	for _, want := range []string{
		"tasklist", "JOVQO-IME.exe", ".bak-ota-", ".old-ota-",
		"move /Y", "copy /Y", ":rollback", "ota-apply.log", `start ""`,
	} {
		if !strings.Contains(script, want) {
			t.Errorf("updater script missing %q", want)
		}
	}
	if !strings.Contains(script, "\r\n") {
		t.Errorf("updater script must use CRLF for cmd.exe")
	}
	t.Logf("deferred script OK: %s (%d bytes)", res.ScriptPath, len(script))
}

// Refusal 1: release without a .sha256 asset.
func TestRefuseNoChecksumAsset(t *testing.T) {
	pkg := makePkg(t, map[string]string{"JOVQO-IME.exe": "NEW"})
	d := &dummyRelease{tag: "v9.9.9", pkg: pkg, shaBody: ""} // no .sha256 asset
	_, client := d.server(t)

	res := client.CheckLatestContext(t.Context(), "1.1.0")
	t.Logf("check: status=%s updatable=%v error=%q", res.Status, res.Updatable, res.Error)
	if res.Status != StatusUpdate || res.Updatable || res.SHA256URL != "" {
		t.Fatalf("expected non-updatable update without sha, got %+v", res)
	}
	dest := t.TempDir()
	if _, err := client.DownloadVerifiedContext(t.Context(), res, dest); !errors.Is(err, ErrNoChecksum) {
		t.Fatalf("want ErrNoChecksum, got %v", err)
	}
	if entries, _ := os.ReadDir(dest); len(entries) != 0 {
		t.Fatalf("refused download left files: %v", entries)
	}
	t.Log("no-.sha256 release refused, nothing downloaded")
}

// Refusal 2: checksum does not match the downloaded package.
func TestRefuseChecksumMismatch(t *testing.T) {
	pkg := makePkg(t, map[string]string{"JOVQO-IME.exe": "NEW"})
	d := &dummyRelease{tag: "v9.9.9", pkg: pkg}
	d.shaBody = sha256Hex([]byte("something else entirely")) + "  JOVQO-IME-Windows-x64.zip\n"
	_, client := d.server(t)

	res := client.CheckLatestContext(t.Context(), "1.1.0")
	if !res.Updatable {
		t.Fatalf("expected updatable, got %+v", res)
	}
	dest := t.TempDir()
	if _, err := client.DownloadVerifiedContext(t.Context(), res, dest); !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("want ErrChecksumMismatch, got %v", err)
	}
	if entries, _ := os.ReadDir(dest); len(entries) != 0 {
		t.Fatalf("mismatched download not deleted: %v", entries)
	}
	t.Log("checksum mismatch refused and download deleted")
}

// Refusal 3: remote version is not newer.
func TestRefuseVersionNotNewer(t *testing.T) {
	pkg := makePkg(t, map[string]string{"JOVQO-IME.exe": "SAME"})
	for _, tag := range []string{"v1.1.0", "v1.0.9"} {
		d := &dummyRelease{tag: tag, pkg: pkg}
		d.shaBody = sha256Hex(pkg) + "  JOVQO-IME-Windows-x64.zip\n"
		_, client := d.server(t)
		res := client.CheckLatestContext(t.Context(), "1.1.0")
		t.Logf("tag=%s current=1.1.0 -> status=%s", tag, res.Status)
		if res.Status != StatusLatest || res.Updatable {
			t.Fatalf("tag %s: expected latest, got %+v", tag, res)
		}
		if _, err := client.DownloadVerifiedContext(t.Context(), res, t.TempDir()); !errors.Is(err, ErrNotNewer) {
			t.Fatalf("tag %s: want ErrNotNewer, got %v", tag, err)
		}
	}
	t.Log("non-newer versions refused")
}

// Unpublished repository (GitHub 404) must report no_release honestly;
// other HTTP failures report error. Neither invents a version.
func TestNoReleaseAndError(t *testing.T) {
	_, client := (&dummyRelease{status: http.StatusNotFound}).server(t)
	res := client.CheckLatestContext(t.Context(), "1.1.0")
	t.Logf("404 -> status=%s error=%q", res.Status, res.Error)
	if res.Status != StatusNoRelease || res.LatestVersion != "" || res.Updatable {
		t.Fatalf("expected no_release, got %+v", res)
	}

	_, client = (&dummyRelease{status: http.StatusInternalServerError}).server(t)
	res = client.CheckLatestContext(t.Context(), "1.1.0")
	t.Logf("500 -> status=%s error=%q", res.Status, res.Error)
	if res.Status != StatusError || res.LatestVersion != "" {
		t.Fatalf("expected error, got %+v", res)
	}
}

func TestVersionCompare(t *testing.T) {
	cases := []struct {
		remote, current string
		newer           bool
	}{
		{"9.9.9", "1.1.0", true},
		{"1.3.2", "1.3.1", true},
		{"1.10.0", "1.9.9", true},
		{"v1.3.2", "1.3.2", false},
		{"1.3.2-beta", "1.3.2", false},
		{"1.3.2", "1.3.2-beta", true},
		{"1.3", "1.3.0", false},
		{"1.3.1", "1.3", true},
	}
	for _, c := range cases {
		if got := IsNewer(c.remote, c.current); got != c.newer {
			t.Errorf("IsNewer(%q,%q)=%v want %v", c.remote, c.current, got, c.newer)
		}
	}
}
