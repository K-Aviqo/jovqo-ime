package ota

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"jovqo-ime/internal/config"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Mirror-first dummy tests. Direct GitHub is simulated by a
// loopback server that fails (403, or a hang for the timeout case)
// and must only be tried after every mirror; the "mirror" is
// another loopback server reached via a prefix prepended to the full
// direct URL, exactly like https://gh-proxy.com/https://github.com/...
// mirrorAllURLs lifts the production github.com-only prefix rule for
// these loopback URLs.

const mirrorAsset = "JOVQO-IME-Windows-x64.zip"

// mirrorWorld bundles a failing direct server and a serving mirror.
type mirrorWorld struct {
	direct    *httptest.Server
	mirror    *httptest.Server
	client    *Client
	directHit atomic.Int32
	mirrorAPI atomic.Int32
	mirrorPkg atomic.Int32
	mirrorSHA atomic.Int32
}

// newMirrorWorld serves pkg/shaBody/digest from the mirror; the direct
// server answers directStatus to everything (metadata, .sha256, package).
func newMirrorWorld(t *testing.T, directStatus int, pkg []byte, shaBody, digest string) *mirrorWorld {
	t.Helper()
	w := &mirrorWorld{}
	w.direct = httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		w.directHit.Add(1)
		rw.WriteHeader(directStatus)
	}))
	t.Cleanup(w.direct.Close)
	w.mirror = httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/repos/"):
			w.mirrorAPI.Add(1)
			asset := map[string]string{
				"name":                 mirrorAsset,
				"browser_download_url": w.direct.URL + "/dl/" + mirrorAsset,
			}
			if digest != "" {
				asset["digest"] = digest
			}
			rw.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(rw).Encode(map[string]interface{}{
				"tag_name":     "v9.9.9",
				"body":         "dummy mirror release",
				"draft":        false,
				"prerelease":   false,
				"published_at": "2026-12-23T00:00:00Z",
				"assets": []map[string]string{
					asset,
					{"name": mirrorAsset + ".sha256",
						"browser_download_url": w.direct.URL + "/dl/" + mirrorAsset + ".sha256"},
				},
			})
		case strings.HasSuffix(r.URL.Path, ".sha256"):
			w.mirrorSHA.Add(1)
			_, _ = rw.Write([]byte(shaBody))
		case strings.HasSuffix(r.URL.Path, ".zip"):
			w.mirrorPkg.Add(1)
			_, _ = rw.Write(pkg)
		default:
			http.NotFound(rw, r)
		}
	}))
	t.Cleanup(w.mirror.Close)
	w.client = &Client{
		APIURL:         w.direct.URL + "/repos/K-Aviqo/jovqo-ime/releases/latest",
		MirrorPrefixes: []string{w.mirror.URL + "/"},
		mirrorAllURLs:  true,
	}
	return w
}

func (w *mirrorWorld) mirrorName(t *testing.T) string {
	t.Helper()
	u, err := url.Parse(w.mirror.URL)
	if err != nil {
		t.Fatal(err)
	}
	return u.Host
}

// Mirror first on check, checksum and package (legacy JSON dummy
// shape): the mirror serves all three and direct (which would 403)
// is never tried, the digest is parsed, and the verified package
// lands on disk with the mirror named as the source.
func TestMirrorFirstCheckAndDownload(t *testing.T) {
	pkg := makePkg(t, map[string]string{"JOVQO-IME.exe": "NEW-EXE-v9.9.9"})
	shaBody := fmt.Sprintf("%s  %s\n", sha256Hex(pkg), mirrorAsset)
	w := newMirrorWorld(t, http.StatusForbidden, pkg, shaBody, "sha256:"+sha256Hex(pkg))

	res := w.client.CheckLatestContext(t.Context(), "1.1.3")
	t.Logf("check via mirror: status=%s source=%s latest=%s expected=%s",
		res.Status, res.Source, res.LatestVersion, res.ExpectedSHA256)
	if res.Status != StatusUpdate || !res.Updatable || res.LatestVersion != "9.9.9" {
		t.Fatalf("expected updatable update via mirror, got %+v", res)
	}
	if res.Source != w.mirrorName(t) {
		t.Fatalf("source = %q, want mirror %q", res.Source, w.mirrorName(t))
	}
	if res.ExpectedSHA256 != sha256Hex(pkg) {
		t.Fatalf("ExpectedSHA256 = %q, want digest %q", res.ExpectedSHA256, sha256Hex(pkg))
	}

	log := &progressLog{}
	dest := t.TempDir()
	staged, err := w.client.DownloadVerifiedProgress(context.Background(), res, dest, log.add)
	if err != nil {
		t.Fatalf("DownloadVerified via mirror: %v", err)
	}
	if got := readFile(t, staged); got != string(pkg) {
		t.Fatalf("staged package bytes differ (%d vs %d)", len(got), len(pkg))
	}
	if w.directHit.Load() != 0 || w.mirrorAPI.Load() != 1 || w.mirrorSHA.Load() != 1 || w.mirrorPkg.Load() != 1 {
		t.Fatalf("hits direct=%d mirrorAPI=%d mirrorSHA=%d mirrorPkg=%d, want direct untouched",
			w.directHit.Load(), w.mirrorAPI.Load(), w.mirrorSHA.Load(), w.mirrorPkg.Load())
	}
	// Progress starts on the mirror source (never direct), then
	// verifies under the mirror source.
	items := log.all()
	var sawMirrorStart, sawVerifyMirror bool
	for i, p := range items {
		if p.Source == "direct" {
			t.Fatalf("progress touched direct before mirror: %+v", items)
		}
		if p.Stage == StageDownloading && p.Source == w.mirrorName(t) && p.Downloaded == 0 && i == 0 {
			sawMirrorStart = true
		}
		if p.Stage == StageVerifying && p.Source == w.mirrorName(t) {
			sawVerifyMirror = true
		}
	}
	if !sawMirrorStart || !sawVerifyMirror {
		t.Fatalf("progress missing mirror start/verify: %+v", items)
	}
	t.Logf("mirror-first download verified: %s (direct hits=%d)", staged, w.directHit.Load())
}

// A mirror serving a .sha256 that does not match the package it
// serves (no digest) is refused and the download deleted.
func TestMirrorWrongSHA256Refused(t *testing.T) {
	pkg := makePkg(t, map[string]string{"JOVQO-IME.exe": "NEW"})
	badSHA := sha256Hex([]byte("not the package")) + "  " + mirrorAsset + "\n"
	w := newMirrorWorld(t, http.StatusForbidden, pkg, badSHA, "")

	res := w.client.CheckLatestContext(t.Context(), "1.1.3")
	if !res.Updatable || res.ExpectedSHA256 != "" {
		t.Fatalf("expected updatable without digest, got %+v", res)
	}
	dest := t.TempDir()
	if _, err := w.client.DownloadVerifiedContext(t.Context(), res, dest); !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("want ErrChecksumMismatch, got %v", err)
	}
	if entries, _ := os.ReadDir(dest); len(entries) != 0 {
		t.Fatalf("refused mirror download left files: %v", entries)
	}
	t.Log("mirror wrong-sha256 refused, nothing left on disk")
}

// Digest disagreements (legacy JSON dummy shape) are refused both ways: .sha256
// content != digest (package never even downloaded), and package
// != digest even when .sha256 agrees with the digest.
func TestDigestMismatchRefused(t *testing.T) {
	pkg := makePkg(t, map[string]string{"JOVQO-IME.exe": "NEW"})

	// Case 1: digest = hash(pkg), mirror .sha256 says something else.
	shaBody := sha256Hex([]byte("tampered checksum")) + "  " + mirrorAsset + "\n"
	w := newMirrorWorld(t, http.StatusForbidden, pkg, shaBody, "sha256:"+sha256Hex(pkg))
	res := w.client.CheckLatestContext(t.Context(), "1.1.3")
	if !res.Updatable {
		t.Fatalf("expected updatable, got %+v", res)
	}
	dest := t.TempDir()
	if _, err := w.client.DownloadVerifiedContext(t.Context(), res, dest); !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("case1: want ErrChecksumMismatch, got %v", err)
	}
	if w.mirrorPkg.Load() != 0 {
		t.Fatalf("case1: package downloaded despite digest/.sha256 disagreement")
	}
	if entries, _ := os.ReadDir(dest); len(entries) != 0 {
		t.Fatalf("case1: files left: %v", entries)
	}

	// Case 2: digest and .sha256 agree on a hash the package lacks.
	other := sha256Hex([]byte("some other package"))
	w2 := newMirrorWorld(t, http.StatusForbidden, pkg, other+"  "+mirrorAsset+"\n", "sha256:"+other)
	res2 := w2.client.CheckLatestContext(t.Context(), "1.1.3")
	dest2 := t.TempDir()
	if _, err := w2.client.DownloadVerifiedContext(t.Context(), res2, dest2); !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("case2: want ErrChecksumMismatch, got %v", err)
	}
	if entries, _ := os.ReadDir(dest2); len(entries) != 0 {
		t.Fatalf("case2: mismatched download not deleted: %v", entries)
	}
	t.Log("digest mismatch refused both ways, downloads deleted")
}

// All sources failing yields StatusError with a per-source summary;
// all sources 404 yields no_release; a 404 mixed with other failures
// is an error, because absence was not confirmed everywhere.
func TestAllSourcesFailAndAll404(t *testing.T) {
	statusServer := func(t *testing.T, code int) *httptest.Server {
		t.Helper()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(code)
		}))
		t.Cleanup(srv.Close)
		return srv
	}
	mkClient := func(direct *httptest.Server, mirrors ...*httptest.Server) *Client {
		prefixes := make([]string, len(mirrors))
		for i, m := range mirrors {
			prefixes[i] = m.URL + "/"
		}
		return &Client{
			APIURL:         direct.URL + "/repos/K-Aviqo/jovqo-ime/releases/latest",
			MirrorPrefixes: prefixes,
			mirrorAllURLs:  true,
		}
	}

	// All fail: direct 403, mirrors 500 and 429.
	res := mkClient(statusServer(t, 403), statusServer(t, 500), statusServer(t, 429)).
		CheckLatestContext(t.Context(), "1.1.3")
	t.Logf("all fail -> status=%s error=%q", res.Status, res.Error)
	if res.Status != StatusError || res.LatestVersion != "" || res.Source != "" {
		t.Fatalf("expected error with no version/source, got %+v", res)
	}
	for _, want := range []string{"direct: HTTP 403", "HTTP 500", "HTTP 429"} {
		if !strings.Contains(res.Error, want) {
			t.Fatalf("error summary missing %q: %q", want, res.Error)
		}
	}
	// Mirrors are tried before direct, so their failures come first.
	if strings.Index(res.Error, "HTTP 500") > strings.Index(res.Error, "direct: HTTP 403") {
		t.Fatalf("mirror failure must precede direct in summary: %q", res.Error)
	}

	// All 404: honestly no_release.
	res = mkClient(statusServer(t, 404), statusServer(t, 404)).
		CheckLatestContext(t.Context(), "1.1.3")
	t.Logf("all 404 -> status=%s error=%q", res.Status, res.Error)
	if res.Status != StatusNoRelease || res.LatestVersion != "" || res.Updatable {
		t.Fatalf("expected no_release, got %+v", res)
	}

	// Mixed 404 + 500: error, not no_release.
	res = mkClient(statusServer(t, 404), statusServer(t, 500)).
		CheckLatestContext(t.Context(), "1.1.3")
	t.Logf("404+500 -> status=%s error=%q", res.Status, res.Error)
	if res.Status != StatusError {
		t.Fatalf("expected error for mixed 404/500, got %+v", res)
	}
}

// A hanging first mirror is cut off by the short mirror timeout and
// the next mirror answers; a hanging direct route (tried last, after
// failing mirrors) is cut off by the short direct timeout instead of
// stalling the check.
func TestMirrorTimeoutFallsBackAndDirectTimeoutCuts(t *testing.T) {
	pkg := makePkg(t, map[string]string{"JOVQO-IME.exe": "NEW"})
	shaBody := sha256Hex(pkg) + "  " + mirrorAsset + "\n"
	w := newMirrorWorld(t, http.StatusForbidden, pkg, shaBody, "")
	hang := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		<-r.Context().Done() // stall until the client gives up
	}))
	t.Cleanup(hang.Close)
	w.client.MirrorPrefixes = []string{hang.URL + "/", w.mirror.URL + "/"}
	w.client.MirrorTimeout = 150 * time.Millisecond

	start := time.Now()
	res := w.client.CheckLatestContext(t.Context(), "1.1.3")
	elapsed := time.Since(start)
	t.Logf("hanging first mirror -> status=%s source=%s in %v", res.Status, res.Source, elapsed)
	if res.Status != StatusUpdate || res.Source != w.mirrorName(t) {
		t.Fatalf("expected update via second mirror after mirror timeout, got %+v", res)
	}
	if w.directHit.Load() != 0 {
		t.Fatalf("direct tried before mirrors exhausted: hits=%d", w.directHit.Load())
	}
	if elapsed > 3*time.Second {
		t.Fatalf("mirror timeout not enforced: took %v", elapsed)
	}

	// Mirrors fail fast, direct hangs: direct timeout cuts it off.
	failMirror := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		rw.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(failMirror.Close)
	client := &Client{
		APIURL:         hang.URL + "/repos/K-Aviqo/jovqo-ime/releases/latest",
		MirrorPrefixes: []string{failMirror.URL + "/"},
		DirectTimeout:  150 * time.Millisecond,
		mirrorAllURLs:  true,
	}
	start = time.Now()
	res = client.CheckLatestContext(t.Context(), "1.1.3")
	elapsed = time.Since(start)
	t.Logf("hanging direct last -> status=%s in %v error=%q", res.Status, elapsed, res.Error)
	if res.Status != StatusError || elapsed > 3*time.Second {
		t.Fatalf("expected fast error after direct timeout, got %+v in %v", res, elapsed)
	}
}

// Candidate chain order (mirrors first, direct last) and the
// github.com-only prefix rule.
func TestSourceCandidatesOrderAndGitHubOnly(t *testing.T) {
	c := &Client{}
	atom := DefaultAtomURL
	cands := c.sourceCandidates(atom)
	want := []string{
		"https://gh-proxy.com/" + atom,
		"https://gh-proxy.org/" + atom,
		atom,
	}
	if len(cands) != len(want) {
		t.Fatalf("candidates = %+v, want %d", cands, len(want))
	}
	for i, cand := range cands {
		if cand.url != want[i] {
			t.Errorf("candidate %d url = %q, want %q", i, cand.url, want[i])
		}
	}
	wantNames := []string{"gh-proxy.com", "gh-proxy.org", "direct"}
	for i, cand := range cands {
		if cand.name != wantNames[i] || cand.mirror != (i < len(cands)-1) {
			t.Errorf("candidate %d = %+v, want name %q", i, cand, wantNames[i])
		}
	}

	dl := "https://github.com/K-Aviqo/jovqo-ime/releases/download/v1.1.3/" + mirrorAsset
	if got := c.sourceCandidates(dl); len(got) != 4 ||
		got[0].name != "r2" ||
		got[0].url != "https://jovqo.pages.dev/ota/files/jovqo-ime/1.1.3/"+mirrorAsset ||
		got[1].url != "https://gh-proxy.com/"+dl ||
		got[2].url != "https://gh-proxy.org/"+dl ||
		got[3].name != "direct" || got[3].url != dl {
		t.Errorf("github.com download candidates wrong: %+v", got)
	}
	for _, raw := range []string{
		"https://example.com/pkg.zip",
		"https://objects.githubusercontent.com/pkg.zip",
		"http://127.0.0.1:1234/pkg.zip",
	} {
		if got := c.sourceCandidates(raw); len(got) != 1 || got[0].url != raw {
			t.Errorf("non-GitHub URL %q must stay direct-only, got %+v", raw, got)
		}
	}
	// Empty prefix list disables mirrors even for GitHub URLs.
	off := &Client{MirrorPrefixes: []string{}}
	if got := off.sourceCandidates(atom); len(got) != 1 || got[0].name != "direct" {
		t.Errorf("mirrors disabled: got %+v", got)
	}
}

// ---- redirect + atom check path (no GitHub API) -------------------------

func atomFeedXML(tag, title, content, updated string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>` +
		`<feed xmlns="http://www.w3.org/2005/Atom">` +
		`<entry><id>tag:github.com,2008:Repository/1/` + tag + `</id>` +
		`<updated>` + updated + `</updated>` +
		`<link rel="alternate" type="text/html" href="https://github.com/K-Aviqo/jovqo-ime/releases/tag/` + tag + `"/>` +
		`<title>` + title + `</title>` +
		`<content type="html">` + content + `</content></entry></feed>`
}

// The check chain is: R2 manifest, mirrored atom feeds
// (gh-proxy.com, then gh-proxy.org), check-only version manifest
// (jsDelivr), direct releases/latest redirect, direct atom.
// Mirrors never carry the latest page; manifests are never
// mirror-prefixed and never appear in the download chain.
func TestCheckAttemptsOrder(t *testing.T) {
	if DefaultLatestURL != "https://github.com/K-Aviqo/jovqo-ime/releases/latest" {
		t.Fatalf("DefaultLatestURL = %q", DefaultLatestURL)
	}
	if DefaultAtomURL != "https://github.com/K-Aviqo/jovqo-ime/releases.atom" {
		t.Fatalf("DefaultAtomURL = %q", DefaultAtomURL)
	}
	wantManifests := []string{
		"https://cdn.jsdelivr.net/gh/K-Aviqo/jovqo-ime@main/ota.json",
	}
	if DefaultR2ManifestURL != "https://jovqo.pages.dev/ota/jovqo-ime.json" {
		t.Fatalf("DefaultR2ManifestURL = %q", DefaultR2ManifestURL)
	}
	if len(DefaultManifestURLs) != len(wantManifests) {
		t.Fatalf("DefaultManifestURLs = %v, want %v", DefaultManifestURLs, wantManifests)
	}
	for i, u := range wantManifests {
		if DefaultManifestURLs[i] != u {
			t.Errorf("manifest %d = %q, want %q", i, DefaultManifestURLs[i], u)
		}
	}
	attempts := (&Client{}).checkAttempts()
	want := []checkAttempt{
		{name: "r2", url: DefaultR2ManifestURL, r2: true},
		{name: "gh-proxy.com", url: "https://gh-proxy.com/" + DefaultAtomURL, mirror: true, atom: true},
		{name: "gh-proxy.org", url: "https://gh-proxy.org/" + DefaultAtomURL, mirror: true, atom: true},
		{name: "cdn.jsdelivr.net", url: wantManifests[0], manifest: true},
		{name: "direct", url: DefaultLatestURL},
		{name: "direct-atom", url: DefaultAtomURL, atom: true},
	}
	if len(attempts) != len(want) {
		t.Fatalf("attempts = %+v, want %d", attempts, len(want))
	}
	for i, att := range attempts {
		if att != want[i] {
			t.Errorf("attempt %d = %+v, want %+v", i, att, want[i])
		}
		if att.mirror && strings.Contains(att.url, "/releases/latest") {
			t.Errorf("mirror attempt %d carries the latest page: %q", i, att.url)
		}
		if att.manifest && (att.mirror || att.atom) {
			t.Errorf("manifest attempt %d must be check-only: %+v", i, att)
		}
	}
	// Manifests never carry package/checksum downloads.
	for _, cand := range (&Client{}).sourceCandidates(DefaultAtomURL) {
		if strings.Contains(cand.url, "jsdelivr") || strings.Contains(cand.url, "pages.dev") {
			t.Errorf("manifest leaked into download chain: %+v", cand)
		}
	}
	// Empty ManifestURLs disables the check-only fallback (R2 and
	// mirrors remain).
	noManifest := (&Client{ManifestURLs: []string{}}).checkAttempts()
	if len(noManifest) != 5 || noManifest[0].name != "r2" || noManifest[3].name != "direct" {
		t.Errorf("manifests disabled: attempts = %+v", noManifest)
	}
}

// Direct redirect (mirrors disabled here; in production it runs
// only after every mirror atom fails): tag comes from Location, the
// redirect is not followed, atom sources are untouched, and the
// fixed CI asset name / download URLs are assembled with no digest.
func TestRedirectLatestTagAndAssetURLs(t *testing.T) {
	var latestHits, atomHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/releases/latest"):
			latestHits.Add(1)
			w.Header().Set("Location", "https://github.com/K-Aviqo/jovqo-ime/releases/tag/v9.9.9")
			w.WriteHeader(http.StatusFound)
		case strings.HasSuffix(r.URL.Path, "/releases.atom"):
			atomHits.Add(1)
			_, _ = w.Write([]byte(atomFeedXML("v8.8.8", "old", "", "2026-01-01T00:00:00Z")))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	client := &Client{
		LatestURL:      srv.URL + "/K-Aviqo/jovqo-ime/releases/latest",
		AtomURL:        srv.URL + "/K-Aviqo/jovqo-ime/releases.atom",
		MirrorPrefixes: []string{},
		ManifestURLs:   []string{},
	}

	res := client.CheckLatestContext(t.Context(), "1.1.3")
	t.Logf("redirect check: status=%s source=%s latest=%s asset=%s dl=%s sha=%s",
		res.Status, res.Source, res.LatestVersion, res.AssetName, res.DownloadURL, res.SHA256URL)
	if res.Status != StatusUpdate || !res.Updatable || res.LatestVersion != "9.9.9" || res.Source != "direct" {
		t.Fatalf("expected updatable v9.9.9 via direct redirect, got %+v", res)
	}
	if res.AssetName != "jovqo-ime-windows-v9.9.9.zip" {
		t.Fatalf("AssetName = %q", res.AssetName)
	}
	wantDL := "https://github.com/K-Aviqo/jovqo-ime/releases/download/v9.9.9/jovqo-ime-windows-v9.9.9.zip"
	if res.DownloadURL != wantDL || res.SHA256URL != wantDL+".sha256" {
		t.Fatalf("URLs = %q / %q, want %q (+.sha256)", res.DownloadURL, res.SHA256URL, wantDL)
	}
	if res.ExpectedSHA256 != "" || res.Notes != "" || res.PublishedAt != "" {
		t.Fatalf("redirect path must leave digest/notes/published empty, got %+v", res)
	}
	if latestHits.Load() != 1 || atomHits.Load() != 0 {
		t.Fatalf("hits latest=%d atom=%d, want 1/0", latestHits.Load(), atomHits.Load())
	}

	res = client.CheckLatestContext(t.Context(), "9.9.9")
	if res.Status != StatusLatest || res.Updatable || res.LatestVersion != "9.9.9" {
		t.Fatalf("expected latest at v9.9.9, got %+v", res)
	}
}

// Mirror atom answers first with tag, stripped notes and updated
// time; neither direct latest nor direct atom is reached.
func TestMirrorAtomFirst(t *testing.T) {
	var directLatestHits, directAtomHits, mirrorAtomHits atomic.Int32
	direct := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/releases.atom") {
			directAtomHits.Add(1)
			_, _ = w.Write([]byte(atomFeedXML("v8.8.8", "old", "", "2026-01-01T00:00:00Z")))
			return
		}
		directLatestHits.Add(1)
		w.WriteHeader(http.StatusForbidden)
	}))
	t.Cleanup(direct.Close)
	mirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "/releases.atom") {
			t.Errorf("mirror asked for non-atom path %q", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		mirrorAtomHits.Add(1)
		content := `&lt;p&gt;修复&lt;strong&gt;候选框&lt;/strong&gt;&lt;/p&gt;` +
			`&lt;p&gt;第二行 &amp;amp; 更多&lt;/p&gt;`
		_, _ = w.Write([]byte(atomFeedXML("v9.9.9", "JOVQO IME v9.9.9", content, "2026-12-23T01:02:03Z")))
	}))
	t.Cleanup(mirror.Close)
	mirrorURL, _ := url.Parse(mirror.URL)
	client := &Client{
		LatestURL:      direct.URL + "/K-Aviqo/jovqo-ime/releases/latest",
		AtomURL:        direct.URL + "/K-Aviqo/jovqo-ime/releases.atom",
		MirrorPrefixes: []string{mirror.URL + "/"},
		ManifestURLs:   []string{},
		mirrorAllURLs:  true,
	}

	res := client.CheckLatestContext(t.Context(), "1.1.3")
	t.Logf("mirror atom check: status=%s source=%s latest=%s notes=%q published=%s",
		res.Status, res.Source, res.LatestVersion, res.Notes, res.PublishedAt)
	if res.Status != StatusUpdate || !res.Updatable || res.LatestVersion != "9.9.9" {
		t.Fatalf("expected updatable v9.9.9 via mirror atom, got %+v", res)
	}
	if res.Source != mirrorURL.Host {
		t.Fatalf("source = %q, want mirror %q", res.Source, mirrorURL.Host)
	}
	if res.Notes != "修复候选框\n第二行 & 更多" {
		t.Fatalf("notes = %q", res.Notes)
	}
	if res.PublishedAt != "2026-12-23T01:02:03Z" || res.ExpectedSHA256 != "" {
		t.Fatalf("published/digest wrong: %+v", res)
	}
	wantDL := "https://github.com/K-Aviqo/jovqo-ime/releases/download/v9.9.9/jovqo-ime-windows-v9.9.9.zip"
	if res.DownloadURL != wantDL || res.SHA256URL != wantDL+".sha256" ||
		res.AssetName != "jovqo-ime-windows-v9.9.9.zip" {
		t.Fatalf("asset URLs wrong: %+v", res)
	}
	if mirrorAtomHits.Load() != 1 || directLatestHits.Load() != 0 || directAtomHits.Load() != 0 {
		t.Fatalf("hits mirrorAtom=%d directLatest=%d directAtom=%d, want 1/0/0",
			mirrorAtomHits.Load(), directLatestHits.Load(), directAtomHits.Load())
	}
}

// Every mirror atom fails (manifests disabled here; the enabled
// order is covered by the manifest dummy tests): the direct
// releases/latest redirect is next, direct atom not reached.
func TestMirrorAtomFailFallsToDirectRedirect(t *testing.T) {
	var directAtomHits atomic.Int32
	direct := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/releases/latest"):
			w.Header().Set("Location", "https://github.com/K-Aviqo/jovqo-ime/releases/tag/v9.9.9")
			w.WriteHeader(http.StatusFound)
		case strings.HasSuffix(r.URL.Path, "/releases.atom"):
			directAtomHits.Add(1)
			_, _ = w.Write([]byte(atomFeedXML("v8.8.8", "old", "", "2026-01-01T00:00:00Z")))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(direct.Close)
	mirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(mirror.Close)
	client := &Client{
		LatestURL:      direct.URL + "/K-Aviqo/jovqo-ime/releases/latest",
		AtomURL:        direct.URL + "/K-Aviqo/jovqo-ime/releases.atom",
		MirrorPrefixes: []string{mirror.URL + "/"},
		ManifestURLs:   []string{},
		mirrorAllURLs:  true,
	}
	res := client.CheckLatestContext(t.Context(), "1.1.3")
	t.Logf("mirror fail -> direct redirect: status=%s source=%s latest=%s", res.Status, res.Source, res.LatestVersion)
	if res.Status != StatusUpdate || res.Source != "direct" || res.LatestVersion != "9.9.9" {
		t.Fatalf("expected update via direct redirect after mirror failure, got %+v", res)
	}
	if directAtomHits.Load() != 0 {
		t.Fatalf("direct atom reached before redirect succeeded: hits=%d", directAtomHits.Load())
	}
}

// Mirror atom + direct latest fail: direct atom is the last resort.
// All sources failing is an error with a per-source summary; all 404
// (including an empty atom feed) is no_release.
func TestDirectAtomFallbackAllFailAndAll404(t *testing.T) {
	mk := func(t *testing.T, latestCode, mirrorCode int, directAtom http.HandlerFunc) *Client {
		t.Helper()
		direct := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/releases.atom") && directAtom != nil {
				directAtom(w, r)
				return
			}
			if strings.HasSuffix(r.URL.Path, "/releases.atom") {
				w.WriteHeader(http.StatusTeapot)
				return
			}
			w.WriteHeader(latestCode)
		}))
		t.Cleanup(direct.Close)
		mirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(mirrorCode)
		}))
		t.Cleanup(mirror.Close)
		return &Client{
			LatestURL:      direct.URL + "/K-Aviqo/jovqo-ime/releases/latest",
			AtomURL:        direct.URL + "/K-Aviqo/jovqo-ime/releases.atom",
			MirrorPrefixes: []string{mirror.URL + "/"},
			ManifestURLs:   []string{},
			mirrorAllURLs:  true,
		}
	}

	// Direct atom fallback succeeds.
	res := mk(t, 500, 500, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(atomFeedXML("v9.9.9", "JOVQO IME v9.9.9", "", "2026-12-23T00:00:00Z")))
	}).CheckLatestContext(t.Context(), "1.1.3")
	t.Logf("direct atom fallback: status=%s source=%s latest=%s notes=%q",
		res.Status, res.Source, res.LatestVersion, res.Notes)
	if res.Status != StatusUpdate || res.Source != "direct-atom" || res.LatestVersion != "9.9.9" {
		t.Fatalf("expected update via direct-atom, got %+v", res)
	}
	if res.Notes != "JOVQO IME v9.9.9" {
		t.Fatalf("empty atom content should fall back to title, notes=%q", res.Notes)
	}

	// All fail: error with per-source summary, no invented version.
	res = mk(t, 403, 500, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}).CheckLatestContext(t.Context(), "1.1.3")
	t.Logf("web all fail -> status=%s error=%q", res.Status, res.Error)
	if res.Status != StatusError || res.LatestVersion != "" || res.Source != "" {
		t.Fatalf("expected error with no version/source, got %+v", res)
	}
	for _, want := range []string{"direct: HTTP 403", "HTTP 500", "direct-atom: HTTP 429"} {
		if !strings.Contains(res.Error, want) {
			t.Fatalf("error summary missing %q: %q", want, res.Error)
		}
	}

	// All 404: no_release.
	res = mk(t, 404, 404, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}).CheckLatestContext(t.Context(), "1.1.3")
	t.Logf("web all 404 -> status=%s error=%q", res.Status, res.Error)
	if res.Status != StatusNoRelease || res.LatestVersion != "" || res.Updatable {
		t.Fatalf("expected no_release, got %+v", res)
	}

	// Empty atom feed counts toward no_release.
	res = mk(t, 404, 404, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<?xml version="1.0"?><feed xmlns="http://www.w3.org/2005/Atom"></feed>`))
	}).CheckLatestContext(t.Context(), "1.1.3")
	if res.Status != StatusNoRelease {
		t.Fatalf("expected no_release for empty atom feed, got %+v", res)
	}
}

// Regression (2026-12-23, mainland no-VPN update failure): the dead
// ghfast.top mirror must stay gone, only gh-proxy.com and
// gh-proxy.org (the two mirrors re-verified serving a legal atom
// feed) remain, check-only manifests sit between mirrors and
// direct, per-source timeouts stay mirror <=8s / manifest <=5s /
// direct 3s, and OTA transports must carry Proxy: nil so stale
// environment proxies cannot break updates.
func TestMirrorChainRegression(t *testing.T) {
	wantPrefixes := []string{
		"https://gh-proxy.com/",
		"https://gh-proxy.org/",
	}
	if len(DefaultMirrorPrefixes) != len(wantPrefixes) {
		t.Fatalf("DefaultMirrorPrefixes = %v, want %v", DefaultMirrorPrefixes, wantPrefixes)
	}
	for i, prefix := range DefaultMirrorPrefixes {
		if prefix != wantPrefixes[i] {
			t.Errorf("mirror %d = %q, want %q", i, prefix, wantPrefixes[i])
		}
		if strings.Contains(prefix, "ghfast") {
			t.Errorf("dead ghfast mirror present: %q", prefix)
		}
	}
	c := &Client{}
	for _, cand := range c.sourceCandidates(DefaultAtomURL) {
		if strings.Contains(cand.url, "ghfast") || strings.Contains(cand.name, "ghfast") {
			t.Errorf("ghfast in download/checksum chain: %+v", cand)
		}
	}
	cands := c.sourceCandidates(DefaultAtomURL)
	if cands[len(cands)-1].name != "direct" {
		t.Errorf("direct must be last in source chain: %+v", cands)
	}
	for _, cand := range cands[:len(cands)-1] {
		if !cand.mirror {
			t.Errorf("non-mirror before direct: %+v", cands)
		}
	}
	attempts := c.checkAttempts()
	for _, att := range attempts {
		if strings.Contains(att.url, "ghfast") || strings.Contains(att.name, "ghfast") {
			t.Errorf("ghfast in check chain: %+v", att)
		}
	}
	if attempts[len(attempts)-2].name != "direct" || attempts[len(attempts)-1].name != "direct-atom" {
		t.Errorf("direct latest/atom must close the check chain: %+v", attempts)
	}
	// R2 manifest first, then mirror atoms, then the check-only
	// manifest, then direct.
	if len(attempts) != 6 {
		t.Fatalf("check chain = %+v, want r2 + 2 mirrors + manifest + direct + direct-atom", attempts)
	}
	if !attempts[0].r2 || attempts[0].url != DefaultR2ManifestURL {
		t.Errorf("R2 manifest attempt must come first: %+v", attempts)
	}
	for _, att := range attempts[1:3] {
		if !att.mirror || !att.atom || att.manifest {
			t.Errorf("mirror atom attempts must follow R2: %+v", attempts)
		}
	}
	if att := attempts[3]; !att.manifest || att.mirror || att.atom {
		t.Errorf("manifest attempt must follow mirrors, before direct: %+v", attempts)
	}
	if defaultDirectTimeout != 3*time.Second || defaultMirrorTimeout != 8*time.Second ||
		defaultManifestTimeout != 5*time.Second {
		t.Errorf("timeouts direct=%v mirror=%v manifest=%v, want 3s/8s/5s",
			defaultDirectTimeout, defaultMirrorTimeout, defaultManifestTimeout)
	}
	if c.attemptTimeout(false) != 3*time.Second || c.attemptTimeout(true) != 8*time.Second {
		t.Errorf("attemptTimeout direct=%v mirror=%v, want 3s/8s",
			c.attemptTimeout(false), c.attemptTimeout(true))
	}
	// One manifest source never gets more than 5s, whatever is set.
	if c.manifestTimeout() != 5*time.Second ||
		(&Client{ManifestTimeout: time.Hour}).manifestTimeout() != 5*time.Second ||
		(&Client{ManifestTimeout: 150 * time.Millisecond}).manifestTimeout() != 150*time.Millisecond {
		t.Errorf("manifestTimeout default/cap/small = %v/%v/%v, want 5s/5s/150ms",
			c.manifestTimeout(), (&Client{ManifestTimeout: time.Hour}).manifestTimeout(),
			(&Client{ManifestTimeout: 150 * time.Millisecond}).manifestTimeout())
	}
	if c.checkAttemptTimeout(checkAttempt{manifest: true}) != 5*time.Second {
		t.Errorf("manifest check timeout = %v, want 5s", c.checkAttemptTimeout(checkAttempt{manifest: true}))
	}
}

// Proxy: nil on every OTA transport, even with proxy environment
// variables set and even for an injected HTTP client.
func TestOTAProxyNil(t *testing.T) {
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:9")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:9")
	if noProxyTransport().Proxy != nil {
		t.Fatal("noProxyTransport Proxy must be nil")
	}
	clients := map[string]*Client{
		"default":           {},
		"injected-nil":      {HTTP: &http.Client{}},
		"injected-envproxy": {HTTP: &http.Client{Transport: &http.Transport{Proxy: http.ProxyFromEnvironment}}},
	}
	for name, client := range clients {
		hc := client.httpClient()
		tr, ok := hc.Transport.(*http.Transport)
		if !ok {
			t.Fatalf("%s: transport %T, want *http.Transport", name, hc.Transport)
		}
		if tr.Proxy != nil {
			t.Errorf("%s: Proxy must be nil (no environment proxy)", name)
		}
	}
}

// ---- check-only manifest fallback (dummy servers) ----------------------
//
// Chain under test: mirror atom -> manifest 1 (jsDelivr dummy) ->
// manifest 2 (Pages dummy) -> direct latest -> direct atom.
// Manifests only report {"version":"x.y.z"}; direct must stay
// untouched while any manifest answers, and must be reached only
// after mirrors AND manifests all fail.

type hitLog struct {
	mu   sync.Mutex
	hits []string
}

func (h *hitLog) add(name string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.hits = append(h.hits, name)
}

func (h *hitLog) all() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.hits...)
}

func dummyServer(t *testing.T, log *hitLog, name string, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log.add(name)
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// manifestWorld wires a failing/serving mirror dummy, the given
// manifest dummies in order, and a direct dummy whose latest page
// redirects to directTag. It returns the client and the hit log.
func manifestWorld(t *testing.T, mirror http.HandlerFunc, manifests []http.HandlerFunc, directTag string) (*Client, *hitLog, []string) {
	t.Helper()
	log := &hitLog{}
	direct := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/releases.atom") {
			log.add("direct-atom")
			_, _ = w.Write([]byte(atomFeedXML("v8.8.8", "old", "", "2026-01-01T00:00:00Z")))
			return
		}
		log.add("direct")
		w.Header().Set("Location", "https://github.com/K-Aviqo/jovqo-ime/releases/tag/"+directTag)
		w.WriteHeader(http.StatusFound)
	}))
	t.Cleanup(direct.Close)
	mirrorSrv := dummyServer(t, log, "mirror", mirror)
	var manifestURLs, manifestHosts []string
	for i, handler := range manifests {
		srv := dummyServer(t, log, fmt.Sprintf("manifest-%d", i+1), handler)
		manifestURLs = append(manifestURLs, srv.URL+"/ota.json")
		u, err := url.Parse(srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		manifestHosts = append(manifestHosts, u.Host)
	}
	client := &Client{
		LatestURL:      direct.URL + "/K-Aviqo/jovqo-ime/releases/latest",
		AtomURL:        direct.URL + "/K-Aviqo/jovqo-ime/releases.atom",
		MirrorPrefixes: []string{mirrorSrv.URL + "/"},
		ManifestURLs:   manifestURLs,
		mirrorAllURLs:  true,
	}
	return client, log, manifestHosts
}

func statusHandler(code int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(code) }
}

func manifestHandler(version string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"version":"` + version + `"}`))
	}
}

func assertHits(t *testing.T, log *hitLog, want []string) {
	t.Helper()
	got := log.all()
	if len(got) != len(want) {
		t.Fatalf("hits = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("hits = %v, want %v", got, want)
		}
	}
}

// Mirrors fail, first manifest fails, second manifest answers:
// update is offered from the manifest version alone (canonical
// asset URLs, no notes/digest), direct is never tried.
func TestManifestFallbackAfterMirrorsDummy(t *testing.T) {
	client, log, hosts := manifestWorld(t,
		statusHandler(http.StatusInternalServerError),
		[]http.HandlerFunc{statusHandler(http.StatusInternalServerError), manifestHandler("9.9.9")},
		"v8.8.8")
	res := client.CheckLatestContext(t.Context(), "1.1.5")
	t.Logf("manifest fallback: status=%s source=%s latest=%s hits=%v",
		res.Status, res.Source, res.LatestVersion, log.all())
	assertHits(t, log, []string{"mirror", "manifest-1", "manifest-2"})
	if res.Status != StatusUpdate || !res.Updatable || res.LatestVersion != "9.9.9" {
		t.Fatalf("expected updatable v9.9.9 via manifest, got %+v", res)
	}
	if res.Source != hosts[1] {
		t.Fatalf("source = %q, want second manifest host %q", res.Source, hosts[1])
	}
	wantDL := "https://github.com/K-Aviqo/jovqo-ime/releases/download/v9.9.9/jovqo-ime-windows-v9.9.9.zip"
	if res.AssetName != "jovqo-ime-windows-v9.9.9.zip" || res.DownloadURL != wantDL ||
		res.SHA256URL != wantDL+".sha256" {
		t.Fatalf("manifest asset URLs wrong: %+v", res)
	}
	if res.Notes != "" || res.PublishedAt != "" || res.ExpectedSHA256 != "" {
		t.Fatalf("manifest path must leave notes/published/digest empty, got %+v", res)
	}
}

// A manifest with a garbage version falls through to the next
// manifest; a manifest equal to the running version reports
// latest. Direct stays untouched either way.
func TestManifestInvalidThenNextAndLatest(t *testing.T) {
	client, log, hosts := manifestWorld(t,
		statusHandler(http.StatusInternalServerError),
		[]http.HandlerFunc{manifestHandler("garbage"), manifestHandler("1.1.5")},
		"v9.9.9")
	res := client.CheckLatestContext(t.Context(), "1.1.5")
	t.Logf("manifest latest: status=%s source=%s latest=%s hits=%v",
		res.Status, res.Source, res.LatestVersion, log.all())
	assertHits(t, log, []string{"mirror", "manifest-1", "manifest-2"})
	if res.Status != StatusLatest || res.Updatable || res.LatestVersion != "1.1.5" {
		t.Fatalf("expected latest at v1.1.5 via manifest, got %+v", res)
	}
	if res.Source != hosts[1] {
		t.Fatalf("source = %q, want second manifest host %q", res.Source, hosts[1])
	}
}

// Mirrors and both manifests fail (invalid JSON, then 404): only
// then is direct tried, and its redirect answers.
func TestManifestsFailThenDirect(t *testing.T) {
	invalidJSON := func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("not json"))
	}
	client, log, _ := manifestWorld(t,
		statusHandler(http.StatusInternalServerError),
		[]http.HandlerFunc{invalidJSON, statusHandler(http.StatusNotFound)},
		"v9.9.9")
	res := client.CheckLatestContext(t.Context(), "1.1.5")
	t.Logf("manifests fail -> direct: status=%s source=%s latest=%s hits=%v",
		res.Status, res.Source, res.LatestVersion, log.all())
	assertHits(t, log, []string{"mirror", "manifest-1", "manifest-2", "direct"})
	if res.Status != StatusUpdate || res.Source != "direct" || res.LatestVersion != "9.9.9" {
		t.Fatalf("expected update via direct after manifests failed, got %+v", res)
	}
}

// A hanging first manifest is cut off by the per-source manifest
// timeout (150ms here; production caps it at 5s) and the second
// manifest answers; direct stays untouched.
func TestManifestTimeoutFallsThrough(t *testing.T) {
	hang := func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done() // stall until the client gives up
	}
	client, log, hosts := manifestWorld(t,
		statusHandler(http.StatusInternalServerError),
		[]http.HandlerFunc{hang, manifestHandler("9.9.9")},
		"v8.8.8")
	client.ManifestTimeout = 150 * time.Millisecond
	start := time.Now()
	res := client.CheckLatestContext(t.Context(), "1.1.5")
	elapsed := time.Since(start)
	t.Logf("hanging manifest -> status=%s source=%s in %v hits=%v",
		res.Status, res.Source, elapsed, log.all())
	assertHits(t, log, []string{"mirror", "manifest-1", "manifest-2"})
	if res.Status != StatusUpdate || res.Source != hosts[1] || res.LatestVersion != "9.9.9" {
		t.Fatalf("expected update via second manifest after timeout, got %+v", res)
	}
	if elapsed > 3*time.Second {
		t.Fatalf("manifest timeout not enforced: took %v", elapsed)
	}
}

// The repository-root ota.json (what jsDelivr serves from main)
// must carry exactly the running version, so a version bump that
// forgets ota.json fails here instead of stranding the fallback.
func TestRepoRootOTAManifestMatchesVersion(t *testing.T) {
	raw, err := os.ReadFile("../../ota.json")
	if err != nil {
		t.Fatalf("read repo-root ota.json: %v", err)
	}
	var manifest struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatalf("parse ota.json %q: %v", raw, err)
	}
	if manifest.Version != config.Version {
		t.Fatalf("ota.json version = %q, want config.Version %q", manifest.Version, config.Version)
	}
	if _, err := parseVersion(manifest.Version); err != nil {
		t.Fatalf("ota.json version %q does not parse: %v", manifest.Version, err)
	}
	t.Logf("ota.json version %s matches config.Version", manifest.Version)
}
