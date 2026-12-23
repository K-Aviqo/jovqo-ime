package ota

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// R2-first dummy tests: a loopback server stands in for the R2 CDN
// (manifest + files under /ota/), another for a gh-proxy mirror.
// No real network, no real GitHub.

const r2Asset = "jovqo-ime-windows-v9.9.9.zip"

type r2World struct {
	r2          *httptest.Server
	mirror      *httptest.Server
	client      *Client
	pkg         []byte
	manifestHit atomic.Int32
	fileHit     atomic.Int32
	shaHit      atomic.Int32
	mirrorHit   atomic.Int32
	// knobs
	manifestBody func() []byte
	filesStatus  int // 0 = serve files, else HTTP status for R2 files
}

func newR2World(t *testing.T) *r2World {
	t.Helper()
	w := &r2World{pkg: makePkg(t, map[string]string{"JOVQO-IME.exe": "NEW-EXE-v9.9.9"})}
	w.manifestBody = func() []byte {
		body, _ := json.Marshal(map[string]any{
			"version": "9.9.9",
			"asset":   r2Asset,
			"sha256":  sha256Hex(w.pkg),
			"size":    len(w.pkg),
			"notes":   "R2 notes",
		})
		return body
	}
	w.r2 = httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/ota/jovqo-ime.json":
			w.manifestHit.Add(1)
			rw.Header().Set("Content-Type", "application/json")
			_, _ = rw.Write(w.manifestBody())
		case strings.HasPrefix(r.URL.Path, "/ota/files/jovqo-ime/9.9.9/"):
			if strings.HasSuffix(r.URL.Path, ".sha256") {
				w.shaHit.Add(1)
			} else {
				w.fileHit.Add(1)
			}
			if w.filesStatus != 0 {
				rw.WriteHeader(w.filesStatus)
				return
			}
			if strings.HasSuffix(r.URL.Path, ".sha256") {
				_, _ = fmt.Fprintf(rw, "%s  %s\n", sha256Hex(w.pkg), r2Asset)
				return
			}
			_, _ = rw.Write(w.pkg)
		default:
			http.NotFound(rw, r)
		}
	}))
	t.Cleanup(w.r2.Close)
	w.mirror = httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		w.mirrorHit.Add(1)
		switch {
		case strings.Contains(r.URL.Path, "/releases.atom"):
			rw.Header().Set("Content-Type", "application/atom+xml")
			_, _ = rw.Write([]byte(atomFeedXML("v9.9.9", "JOVQO v9.9.9",
				"mirror notes", "2026-12-23T00:00:00Z")))
		case strings.HasSuffix(r.URL.Path, ".sha256"):
			_, _ = fmt.Fprintf(rw, "%s  %s\n", sha256Hex(w.pkg), r2Asset)
		case strings.HasSuffix(r.URL.Path, ".zip"):
			_, _ = rw.Write(w.pkg)
		default:
			http.NotFound(rw, r)
		}
	}))
	t.Cleanup(w.mirror.Close)
	w.client = &Client{
		// Dummy atom/latest keep the check off the real GitHub; the
		// explicit R2 override turns the R2 head on against loopback.
		LatestURL:      w.mirror.URL + "/K-Aviqo/jovqo-ime/releases/latest",
		AtomURL:        "https://github.com/K-Aviqo/jovqo-ime/releases.atom",
		MirrorPrefixes: []string{w.mirror.URL + "/"},
		ManifestURLs:   []string{},
		R2BaseURL:      w.r2.URL + "/ota",
		mirrorAllURLs:  true,
	}
	return w
}

// R2 manifest first: update carries R2 download URLs, the GitHub
// fallback chain, manifest sha256/size/notes; mirror untouched.
// Download then comes from R2 files only.
func TestR2FirstCheckAndDownload(t *testing.T) {
	w := newR2World(t)
	res := w.client.CheckLatestContext(t.Context(), "1.1.6")
	if res.Status != StatusUpdate || !res.Updatable || res.LatestVersion != "9.9.9" {
		t.Fatalf("expected updatable v9.9.9 via R2, got %+v", res)
	}
	if res.Source != "r2" {
		t.Fatalf("source = %q, want r2", res.Source)
	}
	wantDL := w.r2.URL + "/ota/files/jovqo-ime/9.9.9/" + r2Asset
	if res.DownloadURL != wantDL || res.SHA256URL != wantDL+".sha256" {
		t.Fatalf("R2 download URLs wrong: %+v", res)
	}
	wantFB := "https://github.com/K-Aviqo/jovqo-ime/releases/download/v9.9.9/" + r2Asset
	if res.FallbackDownloadURL != wantFB || res.FallbackSHA256URL != wantFB+".sha256" {
		t.Fatalf("fallback URLs wrong: %+v", res)
	}
	if res.ExpectedSHA256 != sha256Hex(w.pkg) || res.Size != int64(len(w.pkg)) ||
		res.Notes != "R2 notes" || res.AssetName != r2Asset {
		t.Fatalf("manifest fields not carried: %+v", res)
	}
	if w.mirrorHit.Load() != 0 {
		t.Fatalf("mirror consulted during R2 check: %d hits", w.mirrorHit.Load())
	}
	dir := t.TempDir()
	path, err := w.client.DownloadVerifiedContext(t.Context(), res, dir)
	if err != nil {
		t.Fatalf("R2 download: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != string(w.pkg) {
		t.Fatalf("downloaded package mismatch: %v", err)
	}
	if filepath.Base(path) != r2Asset {
		t.Fatalf("downloaded name = %q, want %q", path, r2Asset)
	}
	if w.shaHit.Load() != 1 || w.fileHit.Load() != 1 || w.mirrorHit.Load() != 0 {
		t.Fatalf("download hits sha=%d file=%d mirror=%d, want 1/1/0",
			w.shaHit.Load(), w.fileHit.Load(), w.mirrorHit.Load())
	}
}

// R2 files 404: checksum and package fall back to the mirror chain
// (gh-proxy stand-in), still verified against the manifest sha256.
func TestR2FilesDownFallsBackToMirror(t *testing.T) {
	w := newR2World(t)
	w.filesStatus = http.StatusNotFound
	res := w.client.CheckLatestContext(t.Context(), "1.1.6")
	if res.Status != StatusUpdate || res.Source != "r2" {
		t.Fatalf("expected update via R2 manifest, got %+v", res)
	}
	path, err := w.client.DownloadVerifiedContext(t.Context(), res, t.TempDir())
	if err != nil {
		t.Fatalf("mirror fallback download: %v", err)
	}
	got, _ := os.ReadFile(path)
	if string(got) != string(w.pkg) {
		t.Fatal("fallback package mismatch")
	}
	if w.shaHit.Load() < 1 || w.fileHit.Load() < 1 || w.mirrorHit.Load() < 2 {
		t.Fatalf("hits sha=%d file=%d mirror=%d, want R2 tried then mirror",
			w.shaHit.Load(), w.fileHit.Load(), w.mirrorHit.Load())
	}
}

// A legacy version-only manifest (or any invalid full manifest) is
// not an R2 answer: the check falls through to the mirror atom.
func TestR2InvalidManifestFallsBackToMirror(t *testing.T) {
	for name, body := range map[string][]byte{
		"version-only": []byte(`{"version":"9.9.9"}`),
		"bad-sha": []byte(`{"version":"9.9.9","asset":"` + r2Asset +
			`","sha256":"nope","size":123}`),
		"bad-size": []byte(`{"version":"9.9.9","asset":"` + r2Asset +
			`","sha256":"` + strings.Repeat("a", 64) + `","size":0}`),
		"traversal": []byte(`{"version":"9.9.9","asset":"../evil.zip",` +
			`"sha256":"` + strings.Repeat("a", 64) + `","size":123}`),
		"garbage": []byte(`<html>not a manifest</html>`),
	} {
		t.Run(name, func(t *testing.T) {
			w := newR2World(t)
			w.manifestBody = func() []byte { return body }
			res := w.client.CheckLatestContext(t.Context(), "1.1.6")
			if res.Status != StatusUpdate || res.LatestVersion != "9.9.9" {
				t.Fatalf("expected update via mirror fallback, got %+v", res)
			}
			if res.Source == "r2" {
				t.Fatalf("invalid manifest must not answer as R2: %+v", res)
			}
			if w.manifestHit.Load() != 1 || w.mirrorHit.Load() < 1 {
				t.Fatalf("hits manifest=%d mirror=%d, want R2 tried then mirror",
					w.manifestHit.Load(), w.mirrorHit.Load())
			}
		})
	}
}

// R2 manifest at the running version is a definitive latest; the
// mirror is never consulted.
func TestR2LatestIsDefinitive(t *testing.T) {
	w := newR2World(t)
	w.manifestBody = func() []byte {
		body, _ := json.Marshal(map[string]any{
			"version": "1.1.6", "asset": "jovqo-ime-windows-v1.1.6.zip",
			"sha256": sha256Hex(w.pkg), "size": len(w.pkg), "notes": "",
		})
		return body
	}
	res := w.client.CheckLatestContext(t.Context(), "1.1.6")
	if res.Status != StatusLatest || res.Source != "r2" || res.Updatable {
		t.Fatalf("expected latest via R2, got %+v", res)
	}
	if w.mirrorHit.Load() != 0 {
		t.Fatalf("mirror consulted after R2 latest: %d hits", w.mirrorHit.Load())
	}
}

// Dummy isolation: with dummy Latest/Atom overrides and no explicit
// R2 override, no R2 attempt is made; NoR2 disables it outright.
func TestR2DummyIsolation(t *testing.T) {
	dummy := &Client{LatestURL: "http://127.0.0.1:1/latest",
		AtomURL: "http://127.0.0.1:1/atom"}
	for _, att := range dummy.checkAttempts() {
		if att.r2 {
			t.Fatalf("R2 leaked into dummy check chain: %+v", att)
		}
	}
	off := &Client{NoR2: true}
	for _, att := range off.checkAttempts() {
		if att.r2 {
			t.Fatalf("NoR2 still has R2 attempt: %+v", att)
		}
	}
	if got := off.sourceCandidates(
		"https://github.com/K-Aviqo/jovqo-ime/releases/download/v9.9.9/" + r2Asset); len(got) != 3 || got[0].name != "gh-proxy.com" {
		t.Fatalf("NoR2 download candidates wrong: %+v", got)
	}
}
