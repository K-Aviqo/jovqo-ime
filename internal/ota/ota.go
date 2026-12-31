// Package ota implements JOVQO IME over-the-air updates.
//
// Flow (professional-product standard, user-confirmed, never silent):
//
//  1. CheckLatest reads the official GitHub repository's releases
//     (K-Aviqo/jovqo-ime, mirror atom feeds first — no GitHub API, whose
//     unauthenticated rate limit returns 403 for many users) and reports
//     update / latest / no_release / error. It only runs when the user
//     clicks "检查更新" — nothing checks in the background, so the
//     zero-telemetry promise is unchanged.
//  2. The UI shows the new version and release notes; the user must
//     explicitly confirm before anything is downloaded or replaced.
//  3. DownloadVerified downloads the package AND its same-name
//     "<asset>.sha256" checksum file, verifies SHA-256 while streaming,
//     and deletes the download on any mismatch. A release without the
//     .sha256 asset is refused outright.
//
// Source order (for users in mainland China without a VPN, where
// direct GitHub times out): R2 first, mirrors next, direct last.
// The check first reads the R2 manifest
// (https://jovqo.pages.dev/ota/jovqo-ime.json, fields
// version/asset/sha256/size/notes, strictly validated), then the
// releases.atom feed through the public mirror prefixes in
// DefaultMirrorPrefixes (gh-proxy.com, then gh-proxy.org), then —
// check only — the version manifest in DefaultManifestURLs
// (jsDelivr), then the direct github.com releases/latest redirect
// (mirrors cannot proxy that page redirect, so it is never
// mirrored), then the direct atom feed. The package and its
// .sha256 file use the same R2 files -> mirror -> direct chain
// (https://jovqo.pages.dev/ota/files/jovqo-ime/<version>/<asset>).
// An R2 manifest's sha256 is enforced three-way (manifest, .sha256
// file, downloaded package); on other paths there is no API asset
// digest, so the same-name .sha256 file is the mandatory checksum —
// R2 and mirrors are untrusted transport, verification is never
// relaxed for them.
// OTA requests never use an environment/system proxy (Proxy: nil):
// a stale proxy variable must not break updates without a VPN.
//  4. Apply backs up the current files as "<name>.bak-ota-<timestamp>"
//     and replaces them. On Windows the running exe and the TSF DLLs
//     (loaded into other apps) cannot be overwritten in place, so Apply
//     generates an updater script that waits for JOVQO-IME.exe to exit,
//     backs up, renames the in-use DLLs aside (Windows permits renaming a
//     loaded image; overwriting/deleting it does not work), copies the
//     new files in, restarts JOVQO-IME.exe, and rolls back from the
//     backups if any step fails. Already-running apps keep the old DLL
//     image mapped until they restart; new processes load the new DLL.
//     Leftover "<name>.old-ota-<timestamp>" files are removed best-effort
//     by CleanupOld on the next start.
//
// Zero third-party dependencies: standard library only.
package ota

import (
	"archive/zip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Repo is the official release repository. The repository has not
// published a release yet; CheckLatest then honestly returns
// StatusNoRelease instead of inventing a version.
const Repo = "K-Aviqo/jovqo-ime"

// DefaultLatestURL is the github.com "latest release" page for Repo.
// A GET answers 302 with Location .../releases/tag/vX.Y.Z, which is
// how the check learns the newest tag without the GitHub API (whose
// unauthenticated rate limit returns 403). Mirrors cannot proxy this
// page redirect, so it is only ever fetched direct.
const DefaultLatestURL = "https://github.com/" + Repo + "/releases/latest"

// DefaultAtomURL is the github.com releases Atom feed for Repo, the
// primary metadata source (mirror prefixes first, direct last). Its
// first entry carries the newest tag, title, notes and updated time.
const DefaultAtomURL = "https://github.com/" + Repo + "/releases.atom"

// DefaultMirrorPrefixes are public GitHub mirror prefixes tried
// first, in order, before any direct github.com request (direct
// GitHub times out from mainland China without a VPN; it stays in
// the chain last for users who can reach it). A mirror URL is the
// prefix prepended to the full original URL, e.g.
// "https://gh-proxy.com/https://github.com/K-Aviqo/jovqo-ime/releases.atom".
// They carry the releases.atom feed and the release assets (package +
// .sha256), never the releases/latest page (its redirect does not
// survive mirroring). Re-checked on 2026-12-23: only these two
// returned a legal releases.atom feed, so they are the whole chain
// (gh-proxy.com -> gh-proxy.org -> direct); previously listed
// mirrors that did not serve a legal atom feed were removed.
// Mirrors only ever carry the same URLs; SHA-256 verification
// against the .sha256 asset is identical whichever source served
// the bytes.
var DefaultMirrorPrefixes = []string{
	"https://gh-proxy.com/",
	"https://gh-proxy.org/",
}

// DefaultR2BaseURL is the own-CDN (R2 via the JOVQO Pages site) OTA
// root: the check manifest is DefaultR2ManifestURL and package files
// live at DefaultR2BaseURL + "/files/jovqo-ime/<version>/<asset>".
const DefaultR2BaseURL = "https://jovqo.pages.dev/ota"

// DefaultR2ManifestURL is tried FIRST by the release check. It
// serves {version, asset, sha256, size, notes} and is strictly
// validated; an invalid or legacy version-only manifest falls
// through to the mirror chain.
const DefaultR2ManifestURL = DefaultR2BaseURL + "/jovqo-ime.json"

// DefaultManifestURLs are check-only version-manifest fallbacks,
// tried in order after the R2 manifest and every mirror atom feed
// fail and before any direct github.com request. Each serves
// {"version":"x.y.z"} (the repository-root ota.json via jsDelivr's
// GitHub CDN; the Pages copy is the R2 manifest, already tried
// first, so it is not repeated here). A check-only manifest only
// reports the newest version number — downloads still try R2 files
// first, then the mirror -> direct chain, and SHA-256 verification
// is unchanged.
var DefaultManifestURLs = []string{
	"https://cdn.jsdelivr.net/gh/K-Aviqo/jovqo-ime@main/ota.json",
}

// Per-attempt timeouts for the release check and the (small) checksum
// fetch, and for waiting on package-download response headers: each
// mirror gets at most 8s, each check-only manifest at most 5s, and
// direct GitHub (tried last) only 3s, so a blocked route cannot
// stall the update. Package download
// bodies are not bound by these (they can be large and slow); they
// keep the generous download timeout and user cancel.
const (
	defaultDirectTimeout   = 3 * time.Second
	defaultMirrorTimeout   = 8 * time.Second
	defaultManifestTimeout = 5 * time.Second
)

// Status is the outcome of a latest-release check.
type Status string

const (
	StatusUpdate    Status = "update"     // a newer release exists
	StatusLatest    Status = "latest"     // already on the newest release
	StatusNoRelease Status = "no_release" // repository has no published release (GitHub 404)
	StatusError     Status = "error"      // network / HTTP / parse failure
)

// Sentinel errors so callers (and tests) can distinguish refusal reasons.
var (
	ErrNotConfirmed     = errors.New("ota: user confirmation is required before applying an update")
	ErrNoChecksum       = errors.New("ota: release has no .sha256 checksum asset; refusing to update")
	ErrChecksumMismatch = errors.New("ota: SHA-256 checksum mismatch; download deleted")
	ErrNotNewer         = errors.New("ota: remote version is not newer than the current version")
	ErrNoAsset          = errors.New("ota: release has no installable Windows package asset")
)

const (
	maxChecksumBytes = 64 << 10
	maxManifestBytes = 64 << 10
	maxPackageBytes  = 512 << 20
	maxExtractBytes  = 512 << 20
	maxNotesRunes    = 4000
)

// Result describes one CheckLatest outcome. DownloadURL/SHA256URL are
// only meaningful when Status == StatusUpdate; Updatable is false when
// a newer release exists but must be refused (no package asset, or no
// same-name .sha256 asset), with the reason in Error.
type Result struct {
	Status         Status `json:"status"`
	CurrentVersion string `json:"current_version"`
	LatestVersion  string `json:"latest_version,omitempty"`
	Notes          string `json:"notes,omitempty"`
	AssetName      string `json:"asset_name,omitempty"`
	DownloadURL    string `json:"download_url,omitempty"`
	SHA256URL      string `json:"sha256_url,omitempty"`
	// ExpectedSHA256 is an optional expected package digest (bare
	// lowercase hex). The redirect/atom check path has no digest and
	// leaves it empty, relying on the mandatory .sha256 asset; only
	// the legacy JSON test-injection path can fill it. When set,
	// DownloadVerified requires both the .sha256 file content and
	// the downloaded package to match it.
	ExpectedSHA256 string `json:"expected_sha256,omitempty"`
	// Size is the package size in bytes from the R2 manifest (0 when
	// unknown, e.g. the mirror/redirect check paths).
	Size int64 `json:"size,omitempty"`
	// FallbackDownloadURL / FallbackSHA256URL carry the canonical
	// GitHub URLs when DownloadURL/SHA256URL point at R2 files, so
	// DownloadVerified can fall back R2 -> gh-proxy.com ->
	// gh-proxy.org -> direct.
	FallbackDownloadURL string `json:"fallback_download_url,omitempty"`
	FallbackSHA256URL   string `json:"fallback_sha256_url,omitempty"`
	// Ed25519 OTA signature fields (JOVQO OTA Signature v1).
	Signature      string `json:"signature,omitempty"`
	KeyID          string `json:"key_id,omitempty"`
	SigURL         string `json:"sig_url,omitempty"`
	FallbackSigURL string `json:"fallback_sig_url,omitempty"`
	// Source names the route that served the release metadata:
	// "direct" (releases/latest redirect), a mirror host such as
	// "gh-proxy.com" (atom feed), a manifest host such as
	// "cdn.jsdelivr.net" or "jovqo.pages.dev" (check-only version
	// manifest), or "direct-atom". Empty when no source succeeded.
	Source      string `json:"source,omitempty"`
	PublishedAt string `json:"published_at,omitempty"`
	Updatable   bool   `json:"updatable"`
	Error       string `json:"error,omitempty"`
}

// Client checks for the latest release. The zero value is usable
// and targets DefaultLatestURL / DefaultAtomURL.
type Client struct {
	// APIURL is a legacy test-injection hook only: when set to a
	// non-default URL, CheckLatestContext speaks the old JSON
	// release-metadata shape to that URL (local dummy servers in
	// tests). Production code leaves it empty and never touches the
	// GitHub API.
	APIURL string
	// LatestURL / AtomURL override DefaultLatestURL / DefaultAtomURL
	// (tests point them at local dummy servers).
	LatestURL string
	AtomURL   string
	HTTP      *http.Client
	UserAgent string
	// MirrorPrefixes overrides DefaultMirrorPrefixes when non-nil
	// (an empty slice disables mirrors entirely, leaving direct
	// only). Prefixes are only ever prepended to github.com URLs.
	MirrorPrefixes []string
	// ManifestURLs overrides DefaultManifestURLs when non-nil (an
	// empty slice disables the check-only manifest fallback).
	// Manifests are only consulted by the release check, after the
	// R2 manifest and every mirror fail.
	ManifestURLs []string
	// R2ManifestURL overrides DefaultR2ManifestURL (tests point it
	// at a dummy server). R2BaseURL overrides DefaultR2BaseURL for
	// deriving R2 file URLs. NoR2 disables the whole R2 head.
	// With LatestURL/AtomURL overridden (dummy servers) and no
	// explicit R2 override, no R2 request is made — a dummy check
	// must never leak to the real CDN.
	R2ManifestURL string
	R2BaseURL     string
	NoR2          bool
	// DirectTimeout / MirrorTimeout bound one check or checksum
	// attempt per source; zero means the defaults (3s / 8s).
	DirectTimeout time.Duration
	MirrorTimeout time.Duration
	// ManifestTimeout bounds one manifest attempt; zero (or any
	// value above the 5s cap) means 5s, a smaller value is honoured
	// (tests). One manifest source never gets more than 5s.
	ManifestTimeout time.Duration
	// TrustedPublicKeys, RevokedKeyIDs, and RequireSignature configure
	// Ed25519 OTA signature verification (JOVQO OTA Signature v1).
	TrustedPublicKeys map[string]ed25519.PublicKey
	RevokedKeyIDs     map[string]bool
	RequireSignature  bool

	// mirrorAllURLs applies mirror prefixes to non-GitHub URLs too.
	// Test-only: dummy servers run on loopback, which production
	// rules deliberately never mirror.
	mirrorAllURLs bool
}

// legacyJSONURL returns the injected JSON metadata URL, if any. An
// APIURL equal to the default latest-page URL is not an injection and
// takes the normal redirect/atom path.
func (c *Client) legacyJSONURL() (string, bool) {
	if c != nil && c.APIURL != "" && c.APIURL != DefaultLatestURL {
		return c.APIURL, true
	}
	return "", false
}

func (c *Client) latestURL() string {
	if c != nil && c.LatestURL != "" {
		return c.LatestURL
	}
	return DefaultLatestURL
}

func (c *Client) atomURL() string {
	if c != nil && c.AtomURL != "" {
		return c.AtomURL
	}
	return DefaultAtomURL
}

// noProxyTransport clones the default transport with Proxy
// explicitly nil: OTA traffic never honours HTTP_PROXY/HTTPS_PROXY
// or other environment proxy settings, which otherwise break
// mirror/direct access when no VPN/proxy is actually running.
func noProxyTransport() *http.Transport {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil
	return tr
}

func (c *Client) httpClient() *http.Client {
	if c != nil && c.HTTP != nil {
		hc := *c.HTTP
		switch tr := hc.Transport.(type) {
		case nil:
			hc.Transport = noProxyTransport()
		case *http.Transport:
			clone := tr.Clone()
			clone.Proxy = nil
			hc.Transport = clone
		}
		return &hc
	}
	return &http.Client{Timeout: 30 * time.Second, Transport: noProxyTransport()}
}

func (c *Client) userAgent() string {
	if c != nil && c.UserAgent != "" {
		return c.UserAgent
	}
	return "JOVQO-IME-OTA"
}

// sourceCandidate is one route to the same logical URL: each mirror
// prefix in order, then direct last.
type sourceCandidate struct {
	name   string // "direct" or the mirror host, e.g. "gh-proxy.com"
	url    string
	mirror bool
}

func (c *Client) mirrorPrefixes() []string {
	if c != nil && c.MirrorPrefixes != nil {
		return c.MirrorPrefixes
	}
	return DefaultMirrorPrefixes
}

func (c *Client) manifestURLs() []string {
	if c != nil && c.ManifestURLs != nil {
		return c.ManifestURLs
	}
	return DefaultManifestURLs
}

// r2ManifestURL returns the R2 manifest to try first, or "" when the
// R2 head is off (NoR2, or dummy LatestURL/AtomURL overrides without
// an explicit R2 override).
func (c *Client) r2ManifestURL() string {
	if c != nil && c.NoR2 {
		return ""
	}
	if c != nil && c.R2ManifestURL != "" {
		return c.R2ManifestURL
	}
	if c != nil && c.R2BaseURL != "" {
		return strings.TrimSuffix(c.R2BaseURL, "/") + "/jovqo-ime.json"
	}
	if c != nil && (c.LatestURL != "" || c.AtomURL != "") {
		return ""
	}
	return DefaultR2ManifestURL
}

// r2BaseURL returns the base for deriving R2 file URLs, or "" when
// derivation is off (same dummy-isolation rule as r2ManifestURL).
func (c *Client) r2BaseURL() string {
	if c != nil && c.NoR2 {
		return ""
	}
	if c != nil && c.R2BaseURL != "" {
		return strings.TrimSuffix(c.R2BaseURL, "/")
	}
	if c != nil && c.R2ManifestURL != "" {
		if u, err := url.Parse(c.R2ManifestURL); err == nil && u.Host != "" {
			return u.Scheme + "://" + u.Host + "/ota"
		}
		return ""
	}
	if c != nil && (c.LatestURL != "" || c.AtomURL != "") {
		return ""
	}
	return DefaultR2BaseURL
}

// isR2FileURL reports whether raw is an R2 OTA file URL (production
// base or the configured dummy base).
func (c *Client) isR2FileURL(raw string) bool {
	if c != nil && c.R2BaseURL != "" &&
		strings.HasPrefix(raw, strings.TrimSuffix(c.R2BaseURL, "/")+"/files/") {
		return true
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" ||
		strings.ToLower(u.Hostname()) != "jovqo.pages.dev" {
		return false
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	return len(parts) == 5 && parts[0] == "ota" && parts[1] == "files" &&
		parts[2] == "jovqo-ime"
}

var githubDownloadRe = regexp.MustCompile(
	`^/[^/]+/jovqo-ime/releases/download/v([^/]+)/([^/]+)$`)

// deriveR2FileURL maps this repo's GitHub download URL to its R2
// file URL, or "" when not derivable / R2 is off.
func (c *Client) deriveR2FileURL(raw string) string {
	base := c.r2BaseURL()
	if base == "" || !isGitHubURL(raw) {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	m := githubDownloadRe.FindStringSubmatch(u.Path)
	if m == nil {
		return ""
	}
	version, err1 := url.PathUnescape(m[1])
	asset, err2 := url.PathUnescape(m[2])
	if err1 != nil || err2 != nil {
		return ""
	}
	return base + "/files/jovqo-ime/" + url.PathEscape(version) +
		"/" + url.PathEscape(asset)
}

// manifestTimeout bounds one check-only manifest attempt at 5s.
func (c *Client) manifestTimeout() time.Duration {
	if c != nil && c.ManifestTimeout > 0 && c.ManifestTimeout < defaultManifestTimeout {
		return c.ManifestTimeout
	}
	return defaultManifestTimeout
}

// isGitHubURL reports whether raw is an HTTPS github.com URL — the
// only URLs mirror prefixes may be added to.
func isGitHubURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" {
		return false
	}
	return strings.ToLower(u.Hostname()) == "github.com"
}

// sourceCandidates expands raw into the ordered source chain: R2
// files first (release downloads of this repo), then mirrors
// (gh-proxy.com, then gh-proxy.org — or the configured prefixes),
// direct last. An R2 file URL yields just the R2 candidate;
// DownloadVerified appends the GitHub fallback chain. Non-GitHub
// URLs stay direct-only. (Check manifests never appear here.)
func (c *Client) sourceCandidates(raw string) []sourceCandidate {
	direct := sourceCandidate{name: "direct", url: raw}
	if c.isR2FileURL(raw) {
		return []sourceCandidate{{name: "r2", url: raw, mirror: true}}
	}
	var head []sourceCandidate
	if r2 := c.deriveR2FileURL(raw); r2 != "" {
		head = append(head, sourceCandidate{name: "r2", url: r2, mirror: true})
	}
	if !isGitHubURL(raw) && (c == nil || !c.mirrorAllURLs) {
		return append(head, direct)
	}
	cands := head
	seen := map[string]bool{}
	for _, prefix := range c.mirrorPrefixes() {
		prefix = strings.TrimSpace(prefix)
		if prefix == "" || seen[prefix] {
			continue
		}
		seen[prefix] = true
		if !strings.HasSuffix(prefix, "/") {
			prefix += "/"
		}
		name := prefix
		if u, err := url.Parse(prefix); err == nil && u.Host != "" {
			name = u.Host
		}
		cands = append(cands, sourceCandidate{name: name, url: prefix + raw, mirror: true})
	}
	return append(cands, direct)
}

// mergeCandidates concatenates candidate chains de-duplicated by URL.
func mergeCandidates(chains ...[]sourceCandidate) []sourceCandidate {
	seen := map[string]bool{}
	var out []sourceCandidate
	for _, chain := range chains {
		for _, cand := range chain {
			if seen[cand.url] {
				continue
			}
			seen[cand.url] = true
			out = append(out, cand)
		}
	}
	return out
}

// attemptTimeout bounds one check/checksum attempt on this source.
func (c *Client) attemptTimeout(mirror bool) time.Duration {
	if mirror {
		if c != nil && c.MirrorTimeout > 0 {
			return c.MirrorTimeout
		}
		return defaultMirrorTimeout
	}
	if c != nil && c.DirectTimeout > 0 {
		return c.DirectTimeout
	}
	return defaultDirectTimeout
}

// CheckLatest checks the official repository for a newer release than
// currentVersion (e.g. config.Version). It never panics and never
// invents a release: an unpublished repository yields StatusNoRelease.
func CheckLatest(currentVersion string) Result {
	return (&Client{}).CheckLatestContext(context.Background(), currentVersion)
}

// CheckLatestContext is CheckLatest with a caller context.
func CheckLatestContext(ctx context.Context, currentVersion string) Result {
	return (&Client{}).CheckLatestContext(ctx, currentVersion)
}

type ghAsset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
	// Digest is GitHub's own hash of the asset, "sha256:<hex>".
	Digest string `json:"digest,omitempty"`
}

// parseAssetDigest converts a legacy-JSON asset digest to bare lowercase hex.
// An absent digest yields ""; a present but malformed or non-SHA-256
// digest is an error — never silently ignored, since ignoring it
// would relax verification exactly when something looks off.
func parseAssetDigest(digest string) (string, error) {
	digest = strings.ToLower(strings.TrimSpace(digest))
	if digest == "" {
		return "", nil
	}
	hexPart, ok := strings.CutPrefix(digest, "sha256:")
	if !ok || !hexHashRe.MatchString(hexPart) {
		return "", fmt.Errorf("ota: unsupported asset digest %q; refusing to update", digest)
	}
	return hexPart, nil
}

// normalizeExpectedSHA256 accepts a bare hex hash or "sha256:<hex>"
// (as stored in Result.ExpectedSHA256) and returns bare lowercase hex.
func normalizeExpectedSHA256(s string) (string, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.TrimPrefix(s, "sha256:")
	if s == "" {
		return "", nil
	}
	if !hexHashRe.MatchString(s) {
		return "", fmt.Errorf("ota: invalid expected SHA-256 %q; refusing to update", s)
	}
	return s, nil
}

type ghRelease struct {
	TagName     string    `json:"tag_name"`
	Body        string    `json:"body"`
	Draft       bool      `json:"draft"`
	Prerelease  bool      `json:"prerelease"`
	PublishedAt string    `json:"published_at"`
	Assets      []ghAsset `json:"assets"`
}

// CheckLatestContext performs the check, in order: (a) the R2
// manifest (strict full-field validation), (b) the releases.atom
// feed through each mirror prefix (gh-proxy.com, then
// gh-proxy.org), then the check-only version manifest (jsDelivr),
// (c) the direct github.com releases/latest redirect, (d) the
// direct atom feed.
// Every source
// failing yields StatusError with a per-source summary; every source
// answering 404 yields StatusNoRelease. The route that answered is
// in Result.Source. (A non-default APIURL switches to the legacy JSON
// shape for local dummy tests only — see Client.APIURL.)
func (c *Client) CheckLatestContext(ctx context.Context, currentVersion string) Result {
	res := Result{CurrentVersion: strings.TrimSpace(currentVersion)}
	if _, err := parseVersion(res.CurrentVersion); err != nil {
		res.Status = StatusError
		res.Error = fmt.Sprintf("invalid current version %q", currentVersion)
		return res
	}
	if legacy, ok := c.legacyJSONURL(); ok {
		return c.checkLatestLegacyJSON(ctx, res, legacy)
	}
	return c.checkLatestWeb(ctx, res)
}

// releaseMeta is the tag/notes metadata one check source reported.
type releaseMeta struct {
	tag         string
	title       string
	notes       string
	publishedAt string
	// R2 manifest only: asset/sha256/size/signature for the R2 download chain.
	asset     string
	sha256    string
	size      int64
	signature string
	keyID     string
	r2        bool
}

// checkAttempt is one metadata source in the check chain.
type checkAttempt struct {
	name     string // "direct", a mirror/manifest host, or "direct-atom"
	url      string
	mirror   bool
	atom     bool // releases.atom feed (mirrored or direct)
	manifest bool // check-only {"version":"x.y.z"} manifest
	r2       bool // R2 full manifest, tried first
}

// checkAttempts builds the ordered chain: R2 manifest first, then
// mirrored atom feeds (gh-proxy.com, then gh-proxy.org), then the
// check-only version manifest (jsDelivr), then the direct latest
// redirect, then the direct atom feed. Mirror prefixes
// follow the github.com-only rule (sourceCandidates), so a
// non-GitHub AtomURL override stays direct-only unless
// mirrorAllURLs; manifest URLs are fetched exactly as configured,
// never mirror-prefixed.
func (c *Client) checkAttempts() []checkAttempt {
	var attempts []checkAttempt
	if r2 := c.r2ManifestURL(); r2 != "" {
		attempts = append(attempts, checkAttempt{name: "r2", url: r2, r2: true})
	}
	for _, cand := range c.sourceCandidates(c.atomURL()) {
		if cand.mirror {
			attempts = append(attempts, checkAttempt{
				name: cand.name, url: cand.url, mirror: true, atom: true,
			})
		}
	}
	seen := map[string]bool{}
	for _, raw := range c.manifestURLs() {
		raw = strings.TrimSpace(raw)
		if raw == "" || seen[raw] {
			continue
		}
		seen[raw] = true
		name := raw
		if u, err := url.Parse(raw); err == nil && u.Host != "" {
			name = u.Host
		}
		attempts = append(attempts, checkAttempt{name: name, url: raw, manifest: true})
	}
	attempts = append(attempts, checkAttempt{name: "direct", url: c.latestURL()})
	attempts = append(attempts, checkAttempt{name: "direct-atom", url: c.atomURL(), atom: true})
	return attempts
}

// checkAttemptTimeout bounds one check attempt: mirror 8s,
// manifest at most 5s, direct 3s.
func (c *Client) checkAttemptTimeout(att checkAttempt) time.Duration {
	if att.manifest || att.r2 {
		return c.manifestTimeout()
	}
	return c.attemptTimeout(att.mirror)
}

func (c *Client) checkLatestWeb(ctx context.Context, res Result) Result {
	attempts := c.checkAttempts()
	var failures []string
	all404 := len(attempts) > 0
	for _, att := range attempts {
		if ctx.Err() != nil {
			break
		}
		var meta releaseMeta
		var code int
		var err error
		switch {
		case att.r2:
			meta, code, err = c.fetchR2Manifest(ctx, att)
		case att.manifest:
			meta, code, err = c.fetchManifest(ctx, att)
		case att.atom:
			meta, code, err = c.fetchAtom(ctx, att)
		default:
			meta, code, err = c.fetchLatestRedirect(ctx, att)
		}
		if err == nil {
			latest := strings.TrimPrefix(strings.TrimSpace(meta.tag), "v")
			latest = strings.TrimPrefix(latest, "V")
			if _, verr := parseVersion(latest); verr != nil {
				// Garbage metadata from one source (e.g. a mirror
				// error page): try the next source.
				all404 = false
				failures = append(failures, fmt.Sprintf("%s: invalid release tag %q", att.name, meta.tag))
				continue
			}
			res.Source = att.name
			res.LatestVersion = latest
			res.Notes = truncateRunes(strings.TrimSpace(meta.notes), maxNotesRunes)
			if res.Notes == "" {
				// The redirect path carries no notes; the atom
				// title is the fallback when content is empty.
				res.Notes = truncateRunes(strings.TrimSpace(meta.title), maxNotesRunes)
			}
			res.PublishedAt = meta.publishedAt
			if !IsNewer(latest, res.CurrentVersion) {
				res.Status = StatusLatest
				return res
			}
			res.Status = StatusUpdate
			if meta.r2 {
				// R2 manifest: download from R2 files first, GitHub
				// canonical URLs as the mirror/direct fallback, and
				// the manifest sha256 enforced three-way.
				res.AssetName = meta.asset
				base := c.r2BaseURL()
				if base == "" {
					base = DefaultR2BaseURL
				}
				res.DownloadURL = base + "/files/jovqo-ime/" +
					url.PathEscape(latest) + "/" + url.PathEscape(meta.asset)
				res.SHA256URL = res.DownloadURL + ".sha256"
				res.FallbackDownloadURL = "https://github.com/" + Repo +
					"/releases/download/v" + latest + "/" + meta.asset
				res.FallbackSHA256URL = res.FallbackDownloadURL + ".sha256"
				res.ExpectedSHA256 = meta.sha256
				res.Size = meta.size
				if meta.signature != "" {
					res.Signature = meta.signature
					res.KeyID = meta.keyID
					res.SigURL = res.DownloadURL + ".sig"
					res.FallbackSigURL = res.FallbackDownloadURL + ".sig"
				}
			} else {
				// CI asset names are fixed (release.yml):
				// jovqo-ime-windows-v{version}.zip plus its same-name
				// .sha256, under the canonical download path. No API
				// digest exists on this path; the .sha256 asset is the
				// mandatory checksum DownloadVerified enforces (the
				// download chain still tries R2 files first).
				res.AssetName = "jovqo-ime-windows-v" + latest + ".zip"
				res.DownloadURL = "https://github.com/" + Repo +
					"/releases/download/v" + latest + "/" + res.AssetName
				res.SHA256URL = res.DownloadURL + ".sha256"
				res.ExpectedSHA256 = ""
			}
			if err := validateURL(res.DownloadURL); err != nil {
				res.Error = err.Error()
				return res
			}
			if err := validateURL(res.SHA256URL); err != nil {
				res.Error = err.Error()
				return res
			}
			res.Updatable = true
			return res
		}
		if code != http.StatusNotFound {
			all404 = false
		}
		failures = append(failures, att.name+": "+err.Error())
	}
	if ctx.Err() != nil {
		res.Status = StatusError
		res.Error = "检查更新已取消：" + ctx.Err().Error()
		return res
	}
	if all404 && len(failures) == len(attempts) {
		// Every source agreed there is no release (404, or an atom
		// feed with no entries). Report no_release honestly; never
		// invent a version. A mix of 404 and other failures is an
		// error, because absence could not be confirmed.
		res.Status = StatusNoRelease
		res.Error = "仓库尚无正式发布（所有来源均返回 404），暂无可更新版本"
		return res
	}
	res.Status = StatusError
	res.Error = "检查更新失败（镜像、版本清单与直连均未成功）：" + strings.Join(failures, "; ")
	return res
}

var releaseTagRe = regexp.MustCompile(`/releases/tag/([^/?#]+)`)

// tagFromReleaseURL extracts the tag from a .../releases/tag/vX.Y.Z
// URL (absolute, relative, or mirror-prefixed — only the path is
// examined).
func tagFromReleaseURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("invalid release URL %q", raw)
	}
	m := releaseTagRe.FindStringSubmatch(u.Path)
	if m == nil {
		return "", fmt.Errorf("no release tag in URL %q", raw)
	}
	tag, err := url.PathUnescape(m[1])
	if err != nil || strings.TrimSpace(tag) == "" {
		return "", fmt.Errorf("invalid release tag in URL %q", raw)
	}
	return strings.TrimSpace(tag), nil
}

// fetchLatestRedirect performs one direct releases/latest attempt
// without following the redirect: GitHub answers 302 with
// Location .../releases/tag/vX.Y.Z (404 when nothing is published).
func (c *Client) fetchLatestRedirect(ctx context.Context, att checkAttempt) (releaseMeta, int, error) {
	var meta releaseMeta
	if err := validateURL(att.url); err != nil {
		return meta, 0, err
	}
	attemptCtx, cancel := context.WithTimeout(ctx, c.checkAttemptTimeout(att))
	defer cancel()
	req, err := http.NewRequestWithContext(attemptCtx, http.MethodGet, att.url, nil)
	if err != nil {
		return meta, 0, err
	}
	req.Header.Set("User-Agent", c.userAgent())
	req.Header.Set("Accept", "text/html")
	hc := *c.httpClient()
	hc.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		return http.ErrUseLastResponse
	}
	resp, err := hc.Do(req)
	if err != nil {
		return meta, 0, fmt.Errorf("network error: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	switch resp.StatusCode {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther,
		http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
		loc := resp.Header.Get("Location")
		if loc == "" {
			return meta, resp.StatusCode, fmt.Errorf("HTTP %d without Location", resp.StatusCode)
		}
		tag, terr := tagFromReleaseURL(loc)
		if terr != nil {
			return meta, resp.StatusCode, terr
		}
		meta.tag = tag
		return meta, resp.StatusCode, nil
	default:
		return meta, resp.StatusCode, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
}

type atomFeed struct {
	Entries []atomEntry `xml:"entry"`
}

type atomEntry struct {
	Title   string     `xml:"title"`
	Updated string     `xml:"updated"`
	Content string     `xml:"content"`
	Links   []atomLink `xml:"link"`
}

type atomLink struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr"`
}

var (
	htmlBreakRe = regexp.MustCompile(`(?i)<br\s*/?>|</(p|li|h[1-6]|div|tr)>`)
	htmlTagRe   = regexp.MustCompile(`<[^>]+>`)
	blankLineRe = regexp.MustCompile(`\n{3,}`)
)

// stripHTMLNotes turns atom content HTML into plain-text notes.
func stripHTMLNotes(s string) string {
	s = htmlBreakRe.ReplaceAllString(s, "\n")
	s = htmlTagRe.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	var lines []string
	for _, line := range strings.Split(s, "\n") {
		lines = append(lines, strings.TrimSpace(line))
	}
	return strings.TrimSpace(blankLineRe.ReplaceAllString(strings.Join(lines, "\n"), "\n\n"))
}

// fetchAtom performs one releases.atom attempt and parses the first
// (newest) entry. A valid feed with no entries counts as 404 for the
// all-sources no_release decision.
func (c *Client) fetchAtom(ctx context.Context, att checkAttempt) (releaseMeta, int, error) {
	var meta releaseMeta
	if err := validateURL(att.url); err != nil {
		return meta, 0, err
	}
	attemptCtx, cancel := context.WithTimeout(ctx, c.checkAttemptTimeout(att))
	defer cancel()
	req, err := http.NewRequestWithContext(attemptCtx, http.MethodGet, att.url, nil)
	if err != nil {
		return meta, 0, err
	}
	req.Header.Set("User-Agent", c.userAgent())
	req.Header.Set("Accept", "application/atom+xml")
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return meta, 0, fmt.Errorf("network error: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		return meta, resp.StatusCode, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var feed atomFeed
	if err := xml.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&feed); err != nil {
		return meta, resp.StatusCode, fmt.Errorf("invalid atom feed: %w", err)
	}
	if len(feed.Entries) == 0 {
		return meta, http.StatusNotFound, fmt.Errorf("atom feed has no release entries")
	}
	entry := feed.Entries[0]
	for _, link := range entry.Links {
		if link.Href == "" {
			continue
		}
		if tag, terr := tagFromReleaseURL(link.Href); terr == nil {
			meta.tag = tag
			break
		}
	}
	if meta.tag == "" {
		return meta, resp.StatusCode, fmt.Errorf("atom entry has no release tag link")
	}
	meta.title = strings.TrimSpace(entry.Title)
	meta.notes = stripHTMLNotes(entry.Content)
	meta.publishedAt = strings.TrimSpace(entry.Updated)
	return meta, resp.StatusCode, nil
}

// fetchManifest performs one check-only version-manifest attempt:
// GET {"version":"x.y.z"} with a per-source timeout of at most 5s
// and Proxy: nil (via httpClient, like every OTA request). It
// reports only the version; notes/published stay empty and the
// caller assembles the canonical asset URLs exactly as for the
// redirect path. An empty or unparseable version is an error, so
// the caller falls through to the next source.
func (c *Client) fetchManifest(ctx context.Context, att checkAttempt) (releaseMeta, int, error) {
	var meta releaseMeta
	if err := validateURL(att.url); err != nil {
		return meta, 0, err
	}
	attemptCtx, cancel := context.WithTimeout(ctx, c.checkAttemptTimeout(att))
	defer cancel()
	req, err := http.NewRequestWithContext(attemptCtx, http.MethodGet, att.url, nil)
	if err != nil {
		return meta, 0, err
	}
	req.Header.Set("User-Agent", c.userAgent())
	req.Header.Set("Accept", "application/json")
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return meta, 0, fmt.Errorf("network error: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		return meta, resp.StatusCode, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var manifest struct {
		Version string `json:"version"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxManifestBytes)).Decode(&manifest); err != nil {
		return meta, resp.StatusCode, fmt.Errorf("invalid version manifest: %w", err)
	}
	meta.tag = strings.TrimSpace(manifest.Version)
	if meta.tag == "" {
		return meta, resp.StatusCode, fmt.Errorf("version manifest has no version")
	}
	return meta, resp.StatusCode, nil
}

var r2AssetRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*\.(zip|exe)$`)

// fetchR2Manifest performs the R2 manifest attempt (tried first):
// GET {version, asset, sha256, size, notes} with a per-source
// timeout of at most 5s and Proxy: nil (via httpClient). Strict
// validation: parseable non-prerelease version, safe asset basename
// (no path separators/traversal), 64-hex sha256, positive size,
// optional string notes. Anything else — including a legacy
// version-only manifest — is an error, so the caller falls through
// to the mirror chain.
func (c *Client) fetchR2Manifest(ctx context.Context, att checkAttempt) (releaseMeta, int, error) {
	var meta releaseMeta
	if err := validateURL(att.url); err != nil {
		return meta, 0, err
	}
	attemptCtx, cancel := context.WithTimeout(ctx, c.checkAttemptTimeout(att))
	defer cancel()
	req, err := http.NewRequestWithContext(attemptCtx, http.MethodGet, att.url, nil)
	if err != nil {
		return meta, 0, err
	}
	req.Header.Set("User-Agent", c.userAgent())
	req.Header.Set("Accept", "application/json")
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return meta, 0, fmt.Errorf("network error: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		return meta, resp.StatusCode, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var manifest struct {
		Version   string `json:"version"`
		Asset     string `json:"asset"`
		SHA256    string `json:"sha256"`
		Size      *int64 `json:"size"`
		Notes     string `json:"notes"`
		Signature string `json:"signature"`
		KeyID     string `json:"key_id"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxManifestBytes)).Decode(&manifest); err != nil {
		return meta, resp.StatusCode, fmt.Errorf("invalid R2 manifest: %w", err)
	}
	version := strings.TrimSpace(manifest.Version)
	version = strings.TrimPrefix(strings.TrimPrefix(version, "v"), "V")
	parsed, verr := parseVersion(version)
	if verr != nil || len(parsed.pre) > 0 {
		return meta, resp.StatusCode, fmt.Errorf("R2 manifest has invalid version %q", manifest.Version)
	}
	if !r2AssetRe.MatchString(manifest.Asset) || strings.Contains(manifest.Asset, "..") {
		return meta, resp.StatusCode, fmt.Errorf("R2 manifest has invalid asset %q", manifest.Asset)
	}
	sha := strings.ToLower(strings.TrimSpace(manifest.SHA256))
	sha = strings.TrimPrefix(sha, "sha256:")
	if !hexHashRe.MatchString(sha) {
		return meta, resp.StatusCode, fmt.Errorf("R2 manifest has invalid sha256")
	}
	if manifest.Size == nil || *manifest.Size <= 0 {
		return meta, resp.StatusCode, fmt.Errorf("R2 manifest has invalid size")
	}
	sig := strings.TrimSpace(manifest.Signature)
	kid := strings.TrimSpace(manifest.KeyID)
	if sig != "" || kid != "" {
		if kid == "" {
			kid = DefaultSigningKeyID
		}
		if !keyIDRe.MatchString(kid) {
			return meta, resp.StatusCode, fmt.Errorf("R2 manifest has invalid key_id")
		}
		if _, serr := decodeSignatureBytes(sig); serr != nil {
			return meta, resp.StatusCode, fmt.Errorf("R2 manifest has invalid signature")
		}
	}
	meta.tag = version
	meta.notes = manifest.Notes
	meta.asset = manifest.Asset
	meta.sha256 = sha
	meta.size = *manifest.Size
	meta.signature = sig
	meta.keyID = kid
	meta.r2 = true
	return meta, resp.StatusCode, nil
}

// checkLatestLegacyJSON is the pre-redirect check shape, kept only
// for the APIURL test injection (local dummy servers): JSON release
// metadata, trying mirrors first and direct last, falling through
// on network error, timeout or HTTP 403/429/5xx (and confirming 404
// across every source before reporting no_release). Production never takes this path.
func (c *Client) checkLatestLegacyJSON(ctx context.Context, res Result, api string) Result {
	if err := validateURL(api); err != nil {
		res.Status = StatusError
		res.Error = err.Error()
		return res
	}

	cands := c.sourceCandidates(api)
	var failures []string
	all404 := len(cands) > 0
	for _, cand := range cands {
		if ctx.Err() != nil {
			break
		}
		rel, code, err := c.fetchRelease(ctx, cand)
		if err == nil {
			if rel.Draft || rel.Prerelease || strings.TrimSpace(rel.TagName) == "" {
				res.Status = StatusNoRelease
				res.Source = cand.name
				res.Error = "仓库尚无正式发布版本"
				return res
			}
			latest := strings.TrimPrefix(strings.TrimSpace(rel.TagName), "v")
			latest = strings.TrimPrefix(latest, "V")
			if _, verr := parseVersion(latest); verr != nil {
				// Garbage metadata from one source (e.g. a mirror
				// error page parsed as JSON): try the next source.
				all404 = false
				failures = append(failures, fmt.Sprintf("%s: invalid release tag %q", cand.name, rel.TagName))
				continue
			}
			res.Source = cand.name
			res.LatestVersion = latest
			res.Notes = truncateRunes(strings.TrimSpace(rel.Body), maxNotesRunes)
			res.PublishedAt = rel.PublishedAt
			if !IsNewer(latest, res.CurrentVersion) {
				res.Status = StatusLatest
				return res
			}
			res.Status = StatusUpdate
			asset, ok := pickPackageAsset(rel.Assets)
			if !ok {
				res.Error = ErrNoAsset.Error()
				return res
			}
			res.AssetName = asset.Name
			res.DownloadURL = asset.URL
			digest, derr := parseAssetDigest(asset.Digest)
			if derr != nil {
				res.Error = derr.Error()
				return res
			}
			res.ExpectedSHA256 = digest
			// The checksum asset must be the same-name
			// "<asset>.sha256" file. A release without it is shown
			// to the user but refused — even when a digest exists,
			// the .sha256 content must still agree with it.
			want := asset.Name + ".sha256"
			for _, a := range rel.Assets {
				if a.Name == want && a.URL != "" {
					res.SHA256URL = a.URL
					break
				}
			}
			if res.SHA256URL == "" {
				res.Error = ErrNoChecksum.Error()
				return res
			}
			if err := validateURL(res.DownloadURL); err != nil {
				res.Error = err.Error()
				return res
			}
			if err := validateURL(res.SHA256URL); err != nil {
				res.Error = err.Error()
				return res
			}
			res.Updatable = true
			return res
		}

		if code != http.StatusNotFound {
			all404 = false
		}
		failures = append(failures, cand.name+": "+err.Error())
		if ctx.Err() != nil {
			break
		}
		// Retryable: network error / timeout (code 0), 404 (only to
		// confirm no_release across all sources), 403/429 (rate
		// limit), 5xx, and undecodable metadata (code 200). Any
		// other HTTP status is a definitive answer: stop here.
		if code != 0 && code != http.StatusOK && code != http.StatusNotFound &&
			code != http.StatusForbidden && code != http.StatusTooManyRequests && code < 500 {
			res.Status = StatusError
			res.Error = "检查更新失败：" + strings.Join(failures, "; ")
			return res
		}
	}

	if ctx.Err() != nil {
		res.Status = StatusError
		res.Error = "检查更新已取消：" + ctx.Err().Error()
		return res
	}
	if all404 && len(failures) == len(cands) {
		// GitHub returns 404 both for "no releases yet" and for a
		// repository that does not exist / is not visible, and every
		// source agreed. Report no_release honestly; never invent
		// a version. A mix of 404 and other failures is an error,
		// because absence could not be confirmed.
		res.Status = StatusNoRelease
		res.Error = "仓库尚无正式发布（所有来源均返回 404），暂无可更新版本"
		return res
	}
	res.Status = StatusError
	res.Error = "检查更新失败（镜像与直连均未成功）：" + strings.Join(failures, "; ")
	return res
}

// fetchRelease performs one legacy-JSON check attempt against one source with a
// per-source timeout. It returns the HTTP status code (0 for network
// errors) alongside any error so the caller can decide on fallback.
func (c *Client) fetchRelease(ctx context.Context, cand sourceCandidate) (ghRelease, int, error) {
	var rel ghRelease
	if err := validateURL(cand.url); err != nil {
		return rel, 0, err
	}
	attemptCtx, cancel := context.WithTimeout(ctx, c.attemptTimeout(cand.mirror))
	defer cancel()
	req, err := http.NewRequestWithContext(attemptCtx, http.MethodGet, cand.url, nil)
	if err != nil {
		return rel, 0, err
	}
	req.Header.Set("User-Agent", c.userAgent())
	req.Header.Set("Accept", "application/json")
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return rel, 0, fmt.Errorf("network error: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		return rel, resp.StatusCode, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&rel); err != nil {
		return rel, resp.StatusCode, fmt.Errorf("invalid release metadata: %w", err)
	}
	return rel, resp.StatusCode, nil
}

// pickPackageAsset prefers the Windows x64 zip package (exe + TSF DLLs),
// then any non-source zip, then a Windows exe. Source archives and
// checksum files are never installable packages.
func pickPackageAsset(assets []ghAsset) (ghAsset, bool) {
	score := func(name string) int {
		n := strings.ToLower(name)
		if strings.Contains(n, "source") || strings.HasSuffix(n, ".sha256") {
			return -1
		}
		switch {
		case strings.HasSuffix(n, ".zip") && strings.Contains(n, "windows"):
			return 4
		case strings.HasSuffix(n, ".zip"):
			return 3
		case strings.HasSuffix(n, ".exe") && strings.Contains(n, "windows"):
			return 2
		case strings.HasSuffix(n, ".exe"):
			return 1
		}
		return -1
	}
	best, bestScore := ghAsset{}, 0
	for _, a := range assets {
		if a.URL == "" {
			continue
		}
		if s := score(a.Name); s > bestScore {
			best, bestScore = a, s
		}
	}
	return best, bestScore > 0
}

// DownloadVerified downloads info's package into destDir and verifies
// its SHA-256 against the release's .sha256 asset. On any failure the
// partial/mismatched file is deleted and an error is returned; a path
// is returned only for a fully verified package.
func DownloadVerified(info Result, destDir string) (string, error) {
	return (&Client{}).DownloadVerifiedContext(context.Background(), info, destDir)
}

// DownloadVerifiedContext is DownloadVerified with a caller context.
func (c *Client) DownloadVerifiedContext(ctx context.Context, info Result, destDir string) (string, error) {
	return c.DownloadVerifiedProgress(ctx, info, destDir, nil)
}

// DownloadVerifiedProgress is DownloadVerifiedContext plus progress
// reporting: downloading (bytes/total/percent/speed/ETA, cancellable
// via ctx), then verifying, and failed/cancelled on any error. The
// partial file is deleted on failure or cancellation alike.
func (c *Client) DownloadVerifiedProgress(ctx context.Context, info Result, destDir string, onProgress ProgressFunc) (string, error) {
	path, downloaded, total, err := c.downloadVerified(ctx, info, destDir, onProgress)
	if err != nil {
		if ctx.Err() != nil {
			failStage(onProgress, info.LatestVersion, downloaded, total, ctx.Err())
			return "", ctx.Err()
		}
		failStage(onProgress, info.LatestVersion, downloaded, total, err)
		return "", err
	}
	return path, nil
}

func (c *Client) downloadVerified(ctx context.Context, info Result, destDir string, onProgress ProgressFunc) (string, int64, int64, error) {
	if info.Status != "" && info.Status != StatusUpdate {
		return "", 0, 0, fmt.Errorf("%w (status=%s)", ErrNotNewer, info.Status)
	}
	if info.CurrentVersion != "" && info.LatestVersion != "" &&
		!IsNewer(info.LatestVersion, info.CurrentVersion) {
		return "", 0, 0, ErrNotNewer
	}
	if info.DownloadURL == "" {
		return "", 0, 0, ErrNoAsset
	}
	if info.SHA256URL == "" {
		return "", 0, 0, ErrNoChecksum
	}
	if err := validateURL(info.DownloadURL); err != nil {
		return "", 0, 0, err
	}
	if err := validateURL(info.SHA256URL); err != nil {
		return "", 0, 0, err
	}
	name := filepath.Base(strings.TrimSpace(info.AssetName))
	if name == "." || name == string(filepath.Separator) || name == "" {
		if u, err := url.Parse(info.DownloadURL); err == nil {
			name = path.Base(u.Path)
		}
	}
	lower := strings.ToLower(name)
	if !strings.HasSuffix(lower, ".zip") && !strings.HasSuffix(lower, ".exe") {
		return "", 0, 0, fmt.Errorf("ota: unsupported package asset %q", name)
	}

	digest, err := normalizeExpectedSHA256(info.ExpectedSHA256)
	if err != nil {
		return "", 0, 0, err
	}
	// The .sha256 file travels the same mirror -> direct chain. With
	// an expected digest, only a .sha256 whose content equals it
	// is accepted; without one, the first valid .sha256 (mirror
	// preferred) is the expected hash. Either way a package is only
	// accepted when its own hash equals that expected value.
	expected, err := c.fetchExpectedHash(ctx, info.SHA256URL,
		info.FallbackSHA256URL, name, digest)
	if err != nil {
		return "", 0, 0, err
	}

	enforceSig := c.signatureEnforced(info)
	sigKeyID := strings.TrimSpace(info.KeyID)
	if sigKeyID == "" {
		sigKeyID = DefaultSigningKeyID
	}
	sigB64 := strings.TrimSpace(info.Signature)
	if enforceSig && sigB64 == "" {
		sigURL := info.SigURL
		if sigURL == "" {
			sigURL = info.DownloadURL + ".sig"
		}
		fbSigURL := info.FallbackSigURL
		if fbSigURL == "" && info.FallbackDownloadURL != "" {
			fbSigURL = info.FallbackDownloadURL + ".sig"
		}
		var serr error
		sigKeyID, sigB64, serr = c.fetchSignature(ctx, sigURL, fbSigURL)
		if serr != nil {
			return "", 0, 0, serr
		}
	}

	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return "", 0, 0, err
	}
	partial := filepath.Join(destDir, ".partial-"+name)
	final := filepath.Join(destDir, name)
	_ = os.Remove(partial)

	// Try each source in order; a failed, interrupted or
	// hash-mismatching download is deleted and re-downloaded from
	// the next source (progress resets to zero on a source switch).
	// Cancellation stops the whole chain immediately.
	var failures []string
	var lastWritten, lastTotal int64
	sawMismatch := false
	downloadCands := c.sourceCandidates(info.DownloadURL)
	if info.FallbackDownloadURL != "" {
		downloadCands = mergeCandidates(downloadCands,
			c.sourceCandidates(info.FallbackDownloadURL))
	}
	for _, cand := range downloadCands {
		if ctx.Err() != nil {
			_ = os.Remove(partial)
			return "", lastWritten, lastTotal, ctx.Err()
		}
		emit(onProgress, Progress{Stage: StageDownloading, Version: info.LatestVersion,
			Source: cand.name, ETASeconds: -1, Cancellable: true})
		written, total, gotHash, derr := c.downloadAttempt(ctx, cand, partial, info, onProgress)
		lastWritten, lastTotal = written, total
		if derr != nil {
			_ = os.Remove(partial)
			failures = append(failures, cand.name+": "+derr.Error())
			if ctx.Err() != nil {
				return "", lastWritten, lastTotal, ctx.Err()
			}
			continue
		}
		lastTotal = written
		emit(onProgress, Progress{Stage: StageVerifying, Version: info.LatestVersion, Source: cand.name,
			Downloaded: written, Total: written, Percent: 100, ETASeconds: -1, Cancellable: true})
		if gotHash != expected {
			_ = os.Remove(partial)
			sawMismatch = true
			failures = append(failures, cand.name+": SHA-256 mismatch, download deleted")
			continue
		}
		if enforceSig {
			var trusted map[string]ed25519.PublicKey
			var revoked map[string]bool
			if c != nil {
				trusted = c.TrustedPublicKeys
				revoked = c.RevokedKeyIDs
			}
			if serr := VerifyPayloadSignature(Repo, info.LatestVersion, name, gotHash, sigB64, sigKeyID, trusted, revoked); serr != nil {
				_ = os.Remove(partial)
				return "", written, written, serr
			}
		}
		_ = os.Remove(final)
		if err := os.Rename(partial, final); err != nil {
			_ = os.Remove(partial)
			return "", written, written, err
		}
		return final, written, written, nil
	}
	if sawMismatch {
		return "", lastWritten, lastTotal,
			fmt.Errorf("%w (%s)", ErrChecksumMismatch, strings.Join(failures, "; "))
	}
	return "", lastWritten, lastTotal,
		fmt.Errorf("ota: download failed from all sources: %s", strings.Join(failures, "; "))
}

// downloadAttempt streams one source's package into partial (truncated
// first) while hashing it. It returns bytes written, the announced
// total, and the hex SHA-256 of what arrived. The caller deletes
// partial on any error or mismatch.
func (c *Client) downloadAttempt(ctx context.Context, cand sourceCandidate, partial string, info Result, onProgress ProgressFunc) (int64, int64, string, error) {
	if err := validateURL(cand.url); err != nil {
		return 0, 0, "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, cand.url, nil)
	if err != nil {
		return 0, 0, "", err
	}
	req.Header.Set("User-Agent", c.userAgent())
	// Downloads can be slow; use a generous overall timeout unless
	// the caller set one, but bound the wait for response headers
	// per source (mirror 8s, direct 3s) so a route that hangs
	// before answering falls through to the next source instead of
	// stalling the update. Transport proxy stays nil (httpClient).
	hc := c.httpClient()
	if tr, ok := hc.Transport.(*http.Transport); ok {
		clone := tr.Clone()
		clone.Proxy = nil
		clone.ResponseHeaderTimeout = c.attemptTimeout(cand.mirror)
		hc.Transport = clone
	}
	if c == nil || c.HTTP == nil {
		hc.Timeout = 10 * time.Minute
	}
	resp, err := hc.Do(req)
	if err != nil {
		return 0, 0, "", fmt.Errorf("download failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		return 0, 0, "", fmt.Errorf("download returned HTTP %d", resp.StatusCode)
	}
	f, err := os.OpenFile(partial, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return 0, 0, "", err
	}
	h := sha256.New()
	pw := newProgressWriter(onProgress, info.LatestVersion, resp.ContentLength, cand.name)
	written, copyErr := io.Copy(io.MultiWriter(f, h, pw), io.LimitReader(resp.Body, maxPackageBytes+1))
	pw.finish()
	closeErr := f.Close()
	switch {
	case written > maxPackageBytes:
		return written, pw.total, "", fmt.Errorf("package exceeds %d bytes; download deleted", maxPackageBytes)
	case copyErr != nil:
		return written, pw.total, "", fmt.Errorf("download failed: %w", copyErr)
	case closeErr != nil:
		return written, pw.total, "", closeErr
	}
	return written, pw.total, hex.EncodeToString(h.Sum(nil)), nil
}

var hexHashRe = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)

// fetchExpectedHash reads the "<hex>  <filename>" checksum file via
// the same mirror -> direct chain as the package. When digest (an
// expected hash from legacy metadata) is known, a source whose
// .sha256 content differs
// from it is rejected and the next source is tried; if no source
// agrees with the digest the update is refused. Without a digest the
// first valid .sha256 wins. No valid checksum from any source means
// refusal — verification is never skipped.
func (c *Client) fetchExpectedHash(ctx context.Context, shaURL, fallbackSHAURL, assetName, digest string) (string, error) {
	var failures []string
	sawDigestMismatch := false
	cands := c.sourceCandidates(shaURL)
	if fallbackSHAURL != "" {
		cands = mergeCandidates(cands, c.sourceCandidates(fallbackSHAURL))
	}
	for _, cand := range cands {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		hash, err := c.fetchChecksumAttempt(ctx, cand, assetName)
		if err != nil {
			failures = append(failures, cand.name+": "+err.Error())
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			continue
		}
		if digest != "" && hash != digest {
			sawDigestMismatch = true
			failures = append(failures, cand.name+": .sha256 content does not match release digest")
			continue
		}
		return hash, nil
	}
	if sawDigestMismatch {
		return "", fmt.Errorf("%w: .sha256 content does not match release digest (%s)",
			ErrChecksumMismatch, strings.Join(failures, "; "))
	}
	return "", fmt.Errorf("ota: checksum download failed from all sources: %s",
		strings.Join(failures, "; "))
}

// fetchChecksumAttempt fetches and parses one source's .sha256 file.
// If the file names a file, it must name the package being downloaded.
func (c *Client) fetchChecksumAttempt(ctx context.Context, cand sourceCandidate, assetName string) (string, error) {
	if err := validateURL(cand.url); err != nil {
		return "", err
	}
	attemptCtx, cancel := context.WithTimeout(ctx, c.attemptTimeout(cand.mirror))
	defer cancel()
	req, err := http.NewRequestWithContext(attemptCtx, http.MethodGet, cand.url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", c.userAgent())
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return "", fmt.Errorf("checksum download failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		return "", fmt.Errorf("checksum download returned HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxChecksumBytes))
	if err != nil {
		return "", err
	}
	fields := strings.Fields(string(raw))
	if len(fields) == 0 || !hexHashRe.MatchString(fields[0]) {
		return "", fmt.Errorf("checksum file does not contain a SHA-256 hash; refusing to update")
	}
	if len(fields) > 1 {
		named := filepath.Base(strings.TrimPrefix(fields[1], "*"))
		if named != assetName {
			return "", fmt.Errorf("checksum file is for %q, not %q; refusing to update", named, assetName)
		}
	}
	return strings.ToLower(fields[0]), nil
}

// validateURL allows HTTPS anywhere, and plain HTTP only to loopback
// (local dummy tests). Release downloads must never travel in cleartext.
func validateURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return fmt.Errorf("ota: invalid URL %q", raw)
	}
	switch u.Scheme {
	case "https":
		return nil
	case "http":
		host := u.Hostname()
		if host == "localhost" {
			return nil
		}
		if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
			return nil
		}
		return fmt.Errorf("ota: refusing non-HTTPS URL %q", raw)
	default:
		return fmt.Errorf("ota: refusing URL scheme %q", u.Scheme)
	}
}

// ---- version comparison -------------------------------------------------

type version struct {
	core []int
	pre  []string // prerelease identifiers, empty for a release
}

func parseVersion(s string) (version, error) {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(strings.TrimPrefix(s, "v"), "V")
	if i := strings.Index(s, "+"); i >= 0 {
		s = s[:i] // build metadata does not affect precedence
	}
	var v version
	core := s
	if i := strings.Index(s, "-"); i >= 0 {
		core = s[:i]
		v.pre = strings.Split(s[i+1:], ".")
	}
	if core == "" {
		return v, fmt.Errorf("empty version")
	}
	for _, p := range strings.Split(core, ".") {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return v, fmt.Errorf("invalid version component %q", p)
		}
		v.core = append(v.core, n)
	}
	return v, nil
}

// CompareVersions returns -1, 0 or +1 (a < b, a == b, a > b) using
// semver precedence: 1.3.2 > 1.3.2-beta, 1.10.0 > 1.9.9.
func CompareVersions(a, b string) int {
	va, errA := parseVersion(a)
	vb, errB := parseVersion(b)
	if errA != nil || errB != nil {
		return strings.Compare(a, b)
	}
	for i := 0; i < len(va.core) || i < len(vb.core); i++ {
		var x, y int
		if i < len(va.core) {
			x = va.core[i]
		}
		if i < len(vb.core) {
			y = vb.core[i]
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	switch {
	case len(va.pre) == 0 && len(vb.pre) == 0:
		return 0
	case len(va.pre) == 0:
		return 1 // release > prerelease
	case len(vb.pre) == 0:
		return -1
	}
	for i := 0; i < len(va.pre) && i < len(vb.pre); i++ {
		x, y := va.pre[i], vb.pre[i]
		if x == y {
			continue
		}
		nx, errX := strconv.Atoi(x)
		ny, errY := strconv.Atoi(y)
		switch {
		case errX == nil && errY == nil:
			if nx < ny {
				return -1
			}
			return 1
		case errX == nil:
			return -1 // numeric < alphanumeric
		case errY == nil:
			return 1
		case x < y:
			return -1
		default:
			return 1
		}
	}
	switch {
	case len(va.pre) < len(vb.pre):
		return -1
	case len(va.pre) > len(vb.pre):
		return 1
	}
	return 0
}

// IsNewer reports whether remote is strictly newer than current.
func IsNewer(remote, current string) bool {
	return CompareVersions(remote, current) > 0
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "\n…"
}

// ---- apply --------------------------------------------------------------

// replaceableFiles is the whitelist of install-dir files an update
// package may replace. Anything else in a zip is ignored, so a package
// can never drop arbitrary files into the install directory.
var replaceableFiles = map[string]string{
	"jovqo-ime.exe":         "JOVQO-IME.exe",
	"jovqo-ime-console.exe": "JOVQO-IME-Console.exe",
	"jovqo-tsf-x64.dll":     "JOVQO-TSF-x64.dll",
	"jovqo-tsf-x86.dll":     "JOVQO-TSF-x86.dll",
}

// FileReplace is one planned file replacement.
type FileReplace struct {
	Name       string `json:"name"`
	StagedPath string `json:"staged_path"`
	TargetPath string `json:"target_path"`
	BackupPath string `json:"backup_path"`
	OldPath    string `json:"old_path"` // rename-aside target for in-use DLLs
}

// ApplyOptions controls Apply. Confirmed must be true — it represents
// the user explicitly confirming the update in the UI after seeing the
// version and release notes. Without it Apply refuses and touches
// nothing.
type ApplyOptions struct {
	Confirmed  bool
	StagedPath string // verified package from DownloadVerified (.zip or .exe)
	InstallDir string // directory containing JOVQO-IME.exe and the TSF DLLs
	// DeferToScript writes a Windows updater script instead of replacing
	// files in-process. Required on Windows, where the running exe and
	// TSF DLLs loaded into other apps cannot be overwritten. The caller
	// launches the script and then exits so the script can proceed.
	DeferToScript bool
	Now           func() time.Time // injectable clock for tests
	// OnProgress, if set, receives backing_up -> installing -> done
	// (or failed) snapshots. These stages are not cancellable: once
	// backup starts the update completes or rolls back.
	OnProgress ProgressFunc
}

// ApplyResult reports what Apply did (or, when Deferred, what the
// updater script will do).
type ApplyResult struct {
	Replaced     bool          `json:"replaced"`
	Deferred     bool          `json:"deferred"`
	ScriptPath   string        `json:"script_path,omitempty"`
	StagingDir   string        `json:"staging_dir"`
	BackupSuffix string        `json:"backup_suffix"`
	Files        []FileReplace `json:"files"`
	Message      string        `json:"message"`
}

// Apply installs a verified package. See the package comment for the
// TSF-DLL-locking strategy. Direct mode (DeferToScript=false) backs up
// and replaces immediately, rolling back on failure; it is used by
// tests and non-Windows runs. Deferred mode only stages files and
// writes the updater script — replacement happens after the caller
// launches the script and exits.
func Apply(opts ApplyOptions) (res *ApplyResult, err error) {
	defer func() {
		if err != nil && opts.Confirmed {
			failStage(opts.OnProgress, "", 0, 0, err)
		}
	}()
	if !opts.Confirmed {
		return nil, ErrNotConfirmed
	}
	if opts.StagedPath == "" || opts.InstallDir == "" {
		return nil, fmt.Errorf("ota: StagedPath and InstallDir are required")
	}
	if _, err := os.Stat(opts.StagedPath); err != nil {
		return nil, fmt.Errorf("ota: staged package: %w", err)
	}
	if err := os.MkdirAll(opts.InstallDir, 0o755); err != nil {
		return nil, err
	}
	now := time.Now
	if opts.Now != nil {
		now = opts.Now
	}
	stamp := now().Format("20060102-150405")
	suffix := ".bak-ota-" + stamp
	staging := filepath.Join(opts.InstallDir, ".jovqo-ota-staging-"+stamp)
	if err := os.MkdirAll(staging, 0o755); err != nil {
		return nil, err
	}

	names, err := stagePackage(opts.StagedPath, staging)
	if err != nil {
		_ = os.RemoveAll(staging)
		return nil, err
	}
	sort.Strings(names)

	res = &ApplyResult{StagingDir: staging, BackupSuffix: suffix}
	for _, name := range names {
		target := filepath.Join(opts.InstallDir, name)
		res.Files = append(res.Files, FileReplace{
			Name:       name,
			StagedPath: filepath.Join(staging, name),
			TargetPath: target,
			BackupPath: target + suffix,
			OldPath:    target + ".old-ota-" + stamp,
		})
	}

	if opts.DeferToScript {
		// The script itself backs up / renames-aside / replaces after
		// this process exits, so these stages report preparation; the
		// script logs the real backup/install to ota-apply.log.
		emit(opts.OnProgress, Progress{Stage: StageBackingUp, Percent: 100, ETASeconds: -1})
		emit(opts.OnProgress, Progress{Stage: StageInstalling, Percent: 100, ETASeconds: -1})
		script := BuildUpdaterScript(opts.InstallDir, res.Files)
		scriptPath := filepath.Join(opts.InstallDir, "jovqo-ota-apply.bat")
		if err := os.WriteFile(scriptPath, []byte(script), 0o644); err != nil {
			return nil, err
		}
		emit(opts.OnProgress, Progress{Stage: StageDone, Percent: 100, ETASeconds: 0})
		res.Deferred = true
		res.ScriptPath = scriptPath
		res.Message = "更新包已校验并暂存；启动更新脚本并退出 JOVQO 后将备份旧版、替换文件并自动重启，失败自动回滚。"
		return res, nil
	}

	// Direct mode: back up first, then replace; roll back on any error.
	emit(opts.OnProgress, Progress{Stage: StageBackingUp, ETASeconds: -1})
	for i, f := range res.Files {
		emit(opts.OnProgress, Progress{Stage: StageBackingUp, ETASeconds: -1,
			Percent: percentOf(int64(i), int64(len(res.Files)))})
		if _, err := os.Stat(f.TargetPath); err == nil {
			if err := copyFile(f.TargetPath, f.BackupPath); err != nil {
				return nil, fmt.Errorf("ota: backup %s: %w", f.Name, err)
			}
		}
	}
	emit(opts.OnProgress, Progress{Stage: StageInstalling, ETASeconds: -1})
	var done []FileReplace
	for _, f := range res.Files {
		emit(opts.OnProgress, Progress{Stage: StageInstalling, ETASeconds: -1,
			Percent: percentOf(int64(len(done)), int64(len(res.Files)))})
		if err := replaceFile(f.StagedPath, f.TargetPath); err != nil {
			for _, d := range done {
				if _, serr := os.Stat(d.BackupPath); serr == nil {
					_ = copyFile(d.BackupPath, d.TargetPath)
				} else {
					_ = os.Remove(d.TargetPath)
				}
			}
			return nil, fmt.Errorf("ota: replace %s failed, rolled back: %w", f.Name, err)
		}
		done = append(done, f)
	}
	_ = os.RemoveAll(staging)
	emit(opts.OnProgress, Progress{Stage: StageDone, Percent: 100, ETASeconds: 0})
	res.Replaced = true
	res.Message = "更新完成，旧版已备份（" + suffix + "）。"
	return res, nil
}

// stagePackage extracts whitelisted files from a .zip package, or
// stages a single .exe as JOVQO-IME.exe. It returns canonical names.
func stagePackage(stagedPath, staging string) ([]string, error) {
	lower := strings.ToLower(stagedPath)
	switch {
	case strings.HasSuffix(lower, ".exe"):
		dst := filepath.Join(staging, "JOVQO-IME.exe")
		if err := copyFile(stagedPath, dst); err != nil {
			return nil, err
		}
		return []string{"JOVQO-IME.exe"}, nil
	case strings.HasSuffix(lower, ".zip"):
		r, err := zip.OpenReader(stagedPath)
		if err != nil {
			return nil, fmt.Errorf("ota: open package: %w", err)
		}
		defer r.Close()
		var names []string
		var total int64
		seen := map[string]bool{}
		for _, entry := range r.File {
			base := path.Base(strings.ReplaceAll(entry.Name, "\\", "/"))
			canonical, ok := replaceableFiles[strings.ToLower(base)]
			if !ok || entry.FileInfo().IsDir() || seen[canonical] {
				continue // ignore non-whitelisted entries entirely
			}
			if entry.UncompressedSize64 > maxExtractBytes {
				return nil, fmt.Errorf("ota: %s too large in package", base)
			}
			rc, err := entry.Open()
			if err != nil {
				return nil, err
			}
			dst := filepath.Join(staging, canonical)
			out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
			if err != nil {
				rc.Close()
				return nil, err
			}
			n, copyErr := io.Copy(out, io.LimitReader(rc, maxExtractBytes+1))
			closeErr := out.Close()
			rc.Close()
			total += n
			if copyErr != nil || closeErr != nil || total > maxExtractBytes {
				return nil, fmt.Errorf("ota: extract %s failed", base)
			}
			seen[canonical] = true
			names = append(names, canonical)
		}
		if !seen["JOVQO-IME.exe"] {
			return nil, fmt.Errorf("ota: package does not contain JOVQO-IME.exe; refusing to apply")
		}
		return names, nil
	default:
		return nil, fmt.Errorf("ota: unsupported package type %q", filepath.Base(stagedPath))
	}
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// replaceFile moves staged over target via a same-directory temp file
// so a crash never leaves a half-written target.
func replaceFile(staged, target string) error {
	tmp := target + ".ota-new"
	_ = os.Remove(tmp)
	if err := copyFile(staged, tmp); err != nil {
		return err
	}
	if err := os.Rename(tmp, target); err != nil {
		// Windows cannot rename over an existing file in some cases.
		_ = os.Remove(target)
		if err2 := os.Rename(tmp, target); err2 != nil {
			_ = os.Remove(tmp)
			return err2
		}
	}
	return nil
}

// BuildUpdaterScript renders the Windows updater batch script: wait for
// JOVQO-IME.exe to exit (max 120s), back up each file, rename in-use
// files aside, copy new files in, restart, and roll back from backups
// on any failure. Progress is appended to ota-apply.log in installDir.
func BuildUpdaterScript(installDir string, files []FileReplace) string {
	// cmd.exe paths: normalize to backslashes regardless of the OS the
	// script was generated on.
	win := func(p string) string { return strings.ReplaceAll(p, "/", `\`) }
	norm := make([]FileReplace, len(files))
	for i, f := range files {
		f.StagedPath, f.TargetPath = win(f.StagedPath), win(f.TargetPath)
		f.BackupPath, f.OldPath = win(f.BackupPath), win(f.OldPath)
		norm[i] = f
	}
	files = norm
	exe := win(filepath.Join(installDir, "JOVQO-IME.exe"))
	logPath := win(filepath.Join(installDir, "ota-apply.log"))
	var b strings.Builder
	line := func(s string) { b.WriteString(s + "\r\n") }

	line("@echo off")
	line("rem JOVQO IME OTA updater - generated by JOVQO. Do not edit.")
	line("setlocal EnableExtensions")
	line(fmt.Sprintf(`set "LOG=%s"`, logPath))
	line(`echo [%date% %time%] JOVQO OTA apply started >> "%LOG%"`)
	line("set /a WAITED=0")
	line(":wait_exe")
	line(`tasklist /FI "IMAGENAME eq JOVQO-IME.exe" 2>nul | find /I "JOVQO-IME.exe" >nul`)
	line("if errorlevel 1 goto exe_gone")
	line("set /a WAITED+=1")
	line("if %WAITED% GEQ 120 goto wait_timeout")
	line("timeout /t 1 /nobreak >nul")
	line("goto wait_exe")
	line(":exe_gone")
	line(`echo [%date% %time%] JOVQO-IME.exe exited, replacing files >> "%LOG%"`)

	for _, f := range files {
		// 1) Backup the current file (rollback source).
		line(fmt.Sprintf(`if exist "%s" copy /Y "%s" "%s" >nul || goto rollback`,
			f.TargetPath, f.TargetPath, f.BackupPath))
		// 2) Rename the current file aside. A TSF DLL loaded into other
		//    apps cannot be overwritten or deleted, but Windows allows
		//    renaming a loaded image; running apps keep the old image
		//    until they restart, new processes load the new DLL.
		line(fmt.Sprintf(`if exist "%s" move /Y "%s" "%s" >nul || goto rollback`,
			f.TargetPath, f.TargetPath, f.OldPath))
		// 3) Copy the new file into place.
		line(fmt.Sprintf(`copy /Y "%s" "%s" >nul || goto rollback`, f.StagedPath, f.TargetPath))
		line(fmt.Sprintf(`echo [%%date%% %%time%%] replaced %s (backup: %s) >> "%%LOG%%"`,
			f.Name, filepath.Base(f.BackupPath)))
	}

	// Success: best-effort cleanup of renamed-aside files (still-loaded
	// DLLs stay until reboot / next-start CleanupOld), drop staging,
	// restart JOVQO.
	for _, f := range files {
		line(fmt.Sprintf(`del /F /Q "%s" >nul 2>&1`, f.OldPath))
	}
	if len(files) > 0 {
		staging := files[0].StagedPath
		if i := strings.LastIndex(staging, `\`); i > 0 {
			staging = staging[:i]
		}
		line(fmt.Sprintf(`rmdir /S /Q "%s" >nul 2>&1`, staging))
	}
	line(`echo [%date% %time%] JOVQO OTA apply succeeded, restarting >> "%LOG%"`)
	line(fmt.Sprintf(`start "" "%s"`, exe))
	line("exit /b 0")

	line(":wait_timeout")
	line(`echo [%date% %time%] JOVQO-IME.exe still running after 120s, update aborted, nothing changed >> "%LOG%"`)
	line("exit /b 2")

	line(":rollback")
	line(`echo [%date% %time%] replace failed, rolling back from backups >> "%LOG%"`)
	for _, f := range files {
		line(fmt.Sprintf(`if exist "%s" copy /Y "%s" "%s" >nul 2>&1`,
			f.BackupPath, f.BackupPath, f.TargetPath))
	}
	line(`echo [%date% %time%] rollback finished, restarting previous version >> "%LOG%"`)
	line(fmt.Sprintf(`start "" "%s"`, exe))
	line("exit /b 1")
	return b.String()
}

// CleanupOld removes leftover "<name>.old-ota-*" files and staging
// directories from a previous update. Best effort: files still loaded
// by running apps simply remain for the next start. Returns how many
// entries were removed.
func CleanupOld(installDir string) int {
	entries, err := os.ReadDir(installDir)
	if err != nil {
		return 0
	}
	removed := 0
	for _, e := range entries {
		name := e.Name()
		if strings.Contains(name, ".old-ota-") || strings.HasPrefix(name, ".jovqo-ota-staging-") {
			if os.RemoveAll(filepath.Join(installDir, name)) == nil {
				removed++
			}
		}
	}
	return removed
}

// RestoreBackups copies every "<name><suffix>" backup in installDir
// back over "<name>" — the manual recovery path if an update ever
// leaves the install broken. suffix is ApplyResult.BackupSuffix.
func RestoreBackups(installDir, suffix string) error {
	if suffix == "" || !strings.HasPrefix(suffix, ".bak-ota-") {
		return fmt.Errorf("ota: invalid backup suffix %q", suffix)
	}
	entries, err := os.ReadDir(installDir)
	if err != nil {
		return err
	}
	restored := 0
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), suffix) {
			continue
		}
		target := filepath.Join(installDir, strings.TrimSuffix(e.Name(), suffix))
		if err := copyFile(filepath.Join(installDir, e.Name()), target); err != nil {
			return fmt.Errorf("ota: restore %s: %w", e.Name(), err)
		}
		restored++
	}
	if restored == 0 {
		return fmt.Errorf("ota: no backups with suffix %q in %s", suffix, installDir)
	}
	return nil
}
