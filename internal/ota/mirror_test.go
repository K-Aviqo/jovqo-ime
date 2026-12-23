package ota

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Mirror fallback dummy tests. Direct GitHub is simulated by a
// loopback server that fails (403, or a hang for the timeout case);
// the "mirror" is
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

// Direct 403 on check, checksum and package (legacy JSON dummy
// shape): the mirror serves all three, the digest is parsed, and the verified
// package lands on disk with the mirror named as the source.
func TestMirrorFallbackCheckAndDownload(t *testing.T) {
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
	if w.directHit.Load() < 3 || w.mirrorAPI.Load() != 1 || w.mirrorSHA.Load() != 1 || w.mirrorPkg.Load() != 1 {
		t.Fatalf("hits direct=%d mirrorAPI=%d mirrorSHA=%d mirrorPkg=%d",
			w.directHit.Load(), w.mirrorAPI.Load(), w.mirrorSHA.Load(), w.mirrorPkg.Load())
	}
	// Progress must show the source switch resetting to zero, then
	// verifying under the mirror source.
	items := log.all()
	var sawReset, sawVerifyMirror bool
	for i, p := range items {
		if p.Stage == StageDownloading && p.Source == w.mirrorName(t) && p.Downloaded == 0 && i > 0 {
			sawReset = true
		}
		if p.Stage == StageVerifying && p.Source == w.mirrorName(t) {
			sawVerifyMirror = true
		}
	}
	if !sawReset || !sawVerifyMirror {
		t.Fatalf("progress missing mirror reset/verify: %+v", items)
	}
	t.Logf("mirror download verified: %s (direct hits=%d)", staged, w.directHit.Load())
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

// A hanging direct route is cut off by the short direct timeout and
// the mirror answers instead.
func TestDirectTimeoutFallsBackToMirror(t *testing.T) {
	pkg := makePkg(t, map[string]string{"JOVQO-IME.exe": "NEW"})
	shaBody := sha256Hex(pkg) + "  " + mirrorAsset + "\n"
	w := newMirrorWorld(t, http.StatusForbidden, pkg, shaBody, "")
	hang := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		<-r.Context().Done() // stall until the client gives up
	}))
	t.Cleanup(hang.Close)
	w.client.APIURL = hang.URL + "/repos/K-Aviqo/jovqo-ime/releases/latest"
	w.client.DirectTimeout = 150 * time.Millisecond

	start := time.Now()
	res := w.client.CheckLatestContext(t.Context(), "1.1.3")
	elapsed := time.Since(start)
	t.Logf("hanging direct -> status=%s source=%s in %v", res.Status, res.Source, elapsed)
	if res.Status != StatusUpdate || res.Source != w.mirrorName(t) {
		t.Fatalf("expected update via mirror after direct timeout, got %+v", res)
	}
	if elapsed > 3*time.Second {
		t.Fatalf("direct timeout not enforced: took %v", elapsed)
	}
}

// Candidate chain order and the github.com-only prefix rule.
func TestSourceCandidatesOrderAndGitHubOnly(t *testing.T) {
	c := &Client{}
	atom := DefaultAtomURL
	cands := c.sourceCandidates(atom)
	want := []string{
		atom,
		"https://gh-proxy.com/" + atom,
		"https://gh-proxy.org/" + atom,
		"https://ghfast.top/" + atom,
	}
	if len(cands) != len(want) {
		t.Fatalf("candidates = %+v, want %d", cands, len(want))
	}
	for i, cand := range cands {
		if cand.url != want[i] {
			t.Errorf("candidate %d url = %q, want %q", i, cand.url, want[i])
		}
	}
	if cands[0].name != "direct" || cands[1].name != "gh-proxy.com" ||
		cands[2].name != "gh-proxy.org" || cands[3].name != "ghfast.top" {
		t.Errorf("candidate names wrong: %+v", cands)
	}

	dl := "https://github.com/K-Aviqo/jovqo-ime/releases/download/v1.1.3/" + mirrorAsset
	if got := c.sourceCandidates(dl); len(got) != 4 || got[1].url != "https://gh-proxy.com/"+dl {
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
	if got := off.sourceCandidates(atom); len(got) != 1 {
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

// The check chain is: direct releases/latest redirect, mirrored atom,
// direct atom. Mirrors never carry the latest page.
func TestCheckAttemptsOrder(t *testing.T) {
	if DefaultLatestURL != "https://github.com/K-Aviqo/jovqo-ime/releases/latest" {
		t.Fatalf("DefaultLatestURL = %q", DefaultLatestURL)
	}
	if DefaultAtomURL != "https://github.com/K-Aviqo/jovqo-ime/releases.atom" {
		t.Fatalf("DefaultAtomURL = %q", DefaultAtomURL)
	}
	attempts := (&Client{}).checkAttempts()
	want := []checkAttempt{
		{name: "direct", url: DefaultLatestURL},
		{name: "gh-proxy.com", url: "https://gh-proxy.com/" + DefaultAtomURL, mirror: true, atom: true},
		{name: "gh-proxy.org", url: "https://gh-proxy.org/" + DefaultAtomURL, mirror: true, atom: true},
		{name: "ghfast.top", url: "https://ghfast.top/" + DefaultAtomURL, mirror: true, atom: true},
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
	}
}

// Direct redirect: tag comes from Location, the redirect is not
// followed, atom sources are untouched, and the fixed CI asset name /
// download URLs are assembled with no expected digest.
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

// Direct latest fails (403): the mirrored atom feed answers with tag,
// stripped notes and updated time; the direct atom is not reached.
func TestMirrorAtomFallback(t *testing.T) {
	var directAtomHits, mirrorAtomHits atomic.Int32
	direct := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/releases.atom") {
			directAtomHits.Add(1)
			_, _ = w.Write([]byte(atomFeedXML("v8.8.8", "old", "", "2026-01-01T00:00:00Z")))
			return
		}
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
	if mirrorAtomHits.Load() != 1 || directAtomHits.Load() != 0 {
		t.Fatalf("hits mirrorAtom=%d directAtom=%d, want 1/0", mirrorAtomHits.Load(), directAtomHits.Load())
	}
}

// Direct latest + mirror atom fail: direct atom is the last resort.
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
