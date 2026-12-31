package modules

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"jovqo-ime/internal/config"
	"jovqo-ime/internal/data"
	"jovqo-ime/internal/engine"
)

// Hotword dictionary auto-update (download-only) with snapshot versioning and atomic rollback.
// Source: rime-ice (https://github.com/iDvel/rime-ice), GPL-3.0-or-later.
// Never uploads user input. Failure or corruption keeps/restores the previous healthy dictionary.
// User-learned frequencies live in user_dict.json and are untouched.
const DefaultDictSourceURL = "https://raw.githubusercontent.com/iDvel/rime-ice/main/cn_dicts/ext.dict.yaml"

const (
	defaultMaxDictSnapshots = 10
	maxHotwordFileBytes     = 64 << 20
)

var (
	ErrEmptyDictionary   = errors.New("dict: candidate hotword dictionary has no valid entries")
	ErrSnapshotNotFound  = errors.New("dict: requested snapshot not found")
	ErrNoRollbackTarget  = errors.New("dict: no previous snapshot available to roll back to")
	ErrCorruptSnapshot   = errors.New("dict: snapshot checksum verification failed")
)

// DictSnapshot records metadata for one persisted hotword dictionary version.
type DictSnapshot struct {
	ID         string `json:"id"`
	CreatedAt  string `json:"created_at"`
	EntryCount int    `json:"entry_count"`
	SHA256     string `json:"sha256"`
	SourceURL  string `json:"source_url,omitempty"`
	FileName   string `json:"file_name"`
}

type dictManifest struct {
	ActiveID  string         `json:"active_id"`
	UpdatedAt string         `json:"updated_at"`
	Snapshots []DictSnapshot `json:"snapshots"`
}

// DictManager manages validated hotword updates, versioned snapshots, and atomic rollback.
type DictManager struct {
	mu           sync.Mutex
	eng          *engine.Engine
	dataDir      string
	activePath   string
	snapDir      string
	manifestPath string
	maxSnapshots int
	manifest     dictManifest
	nowFn        func() time.Time
}

// NewDictManager creates a hotword dictionary manager under dataDir and loads any existing manifest.
func NewDictManager(eng *engine.Engine, dataDir string) *DictManager {
	dm := &DictManager{
		eng:          eng,
		dataDir:      dataDir,
		activePath:   filepath.Join(dataDir, "hotwords.tsv"),
		snapDir:      filepath.Join(dataDir, "dict_snapshots"),
		manifestPath: filepath.Join(dataDir, "dict_snapshots", "manifest.json"),
		maxSnapshots: defaultMaxDictSnapshots,
		nowFn:        time.Now,
	}
	_ = dm.loadManifest()
	return dm
}

func (dm *DictManager) loadManifest() error {
	raw, err := os.ReadFile(dm.manifestPath)
	if err != nil {
		return err
	}
	var m dictManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return err
	}
	dm.manifest = m
	return nil
}

func (dm *DictManager) saveManifestLocked() error {
	if err := os.MkdirAll(dm.snapDir, 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(dm.manifest, "", "  ")
	if err != nil {
		return err
	}
	tmp := dm.manifestPath + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, dm.manifestPath)
}

// ListSnapshots returns all known snapshots (newest first) and the currently active snapshot ID.
func (dm *DictManager) ListSnapshots() (string, []DictSnapshot) {
	dm.mu.Lock()
	defer dm.mu.Unlock()
	snaps := make([]DictSnapshot, len(dm.manifest.Snapshots))
	copy(snaps, dm.manifest.Snapshots)
	sort.Slice(snaps, func(i, j int) bool {
		return snaps[i].CreatedAt > snaps[j].CreatedAt
	})
	return dm.manifest.ActiveID, snaps
}

// ValidateHotwordsFile parses and validates a candidate hotwords file before it is applied.
// Returns the parsed entries and the file's SHA-256 hex digest.
func ValidateHotwordsFile(path string) ([]data.DictEntry, string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, "", err
	}
	defer f.Close()

	h := sha256.New()
	tee := io.TeeReader(io.LimitReader(f, maxHotwordFileBytes+1), h)
	var out []data.DictEntry
	sc := bufio.NewScanner(tee)
	sc.Buffer(make([]byte, 0, 128*1024), 1024*1024)
	inBody := false
	sawSeparator := false
	var rawLines []string
	for sc.Scan() {
		line := sc.Text()
		if line == "..." {
			inBody = true
			sawSeparator = true
			continue
		}
		if !inBody {
			rawLines = append(rawLines, line)
			continue
		}
		if entry, ok := parseHotwordLine(line); ok {
			out = append(out, entry)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, "", err
	}
	// Also support headerless TSV hotword files (when no "..." YAML separator exists)
	if !sawSeparator {
		for _, line := range rawLines {
			if entry, ok := parseHotwordLine(line); ok {
				out = append(out, entry)
			}
		}
	}
	if len(out) == 0 {
		return nil, "", ErrEmptyDictionary
	}
	return out, hex.EncodeToString(h.Sum(nil)), nil
}

func parseHotwordLine(line string) (data.DictEntry, bool) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, "#") {
		return data.DictEntry{}, false
	}
	parts := strings.Split(line, "\t")
	if len(parts) < 2 {
		return data.DictEntry{}, false
	}
	word := strings.TrimSpace(parts[0])
	code := strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(parts[1])), " "))
	if word == "" || code == "" {
		return data.DictEntry{}, false
	}
	weight := 1000
	if len(parts) >= 3 {
		if w, err := strconv.Atoi(strings.TrimSpace(parts[2])); err == nil && w > 0 {
			weight = w
		}
	}
	return data.DictEntry{Word: word, Code: code, Weight: weight}, true
}

// ApplyFromFile validates candidatePath, snapshots the current dictionary if needed,
// atomically activates the new dictionary, and hot-reloads Engine indices.
// If anything fails, the previous healthy dictionary and engine indices remain intact.
func (dm *DictManager) ApplyFromFile(candidatePath, sourceURL string) (DictSnapshot, error) {
	dm.mu.Lock()
	defer dm.mu.Unlock()

	entries, digest, err := ValidateHotwordsFile(candidatePath)
	if err != nil {
		return DictSnapshot{}, err
	}
	if err := os.MkdirAll(dm.snapDir, 0o755); err != nil {
		return DictSnapshot{}, err
	}

	// Ensure existing active hotwords.tsv (if created externally before DictManager) is snapshotted first
	if dm.manifest.ActiveID == "" {
		if prevEntries, prevHash, perr := ValidateHotwordsFile(dm.activePath); perr == nil {
			_, _ = dm.recordSnapshotLocked(dm.activePath, prevEntries, prevHash, "pre-existing")
		}
	}

	snap, err := dm.recordSnapshotLocked(candidatePath, entries, digest, sourceURL)
	if err != nil {
		return DictSnapshot{}, err
	}

	// Atomic replace of active hotwords.tsv; roll back on copy/rename failure
	prevActiveBackup := dm.activePath + ".prev-tmp"
	hadPrev := false
	if _, serr := os.Stat(dm.activePath); serr == nil {
		if cerr := copyDictFile(dm.activePath, prevActiveBackup); cerr == nil {
			hadPrev = true
		}
	}
	defer os.Remove(prevActiveBackup)

	if err := atomicCopyFile(candidatePath, dm.activePath); err != nil {
		if hadPrev {
			_ = atomicCopyFile(prevActiveBackup, dm.activePath)
		}
		return DictSnapshot{}, fmt.Errorf("dict: activate hotwords failed (kept previous): %w", err)
	}

	if dm.eng != nil {
		dm.eng.ReplaceHotwords(entries)
	}
	dm.manifest.ActiveID = snap.ID
	dm.manifest.UpdatedAt = dm.nowFn().UTC().Format(time.RFC3339)
	dm.pruneSnapshotsLocked()
	_ = dm.saveManifestLocked()
	return snap, nil
}

func (dm *DictManager) recordSnapshotLocked(srcPath string, entries []data.DictEntry, digest, sourceURL string) (DictSnapshot, error) {
	now := dm.nowFn().UTC()
	id := fmt.Sprintf("dict-%s-%s", now.Format("20060102-150405.000000000"), digest[:8])
	fileName := id + ".tsv"
	dst := filepath.Join(dm.snapDir, fileName)
	if err := atomicCopyFile(srcPath, dst); err != nil {
		return DictSnapshot{}, err
	}
	snap := DictSnapshot{
		ID:         id,
		CreatedAt:  now.Format(time.RFC3339Nano),
		EntryCount: len(entries),
		SHA256:     digest,
		SourceURL:  sourceURL,
		FileName:   fileName,
	}
	dm.manifest.Snapshots = append(dm.manifest.Snapshots, snap)
	return snap, nil
}

func (dm *DictManager) pruneSnapshotsLocked() {
	if dm.maxSnapshots <= 0 || len(dm.manifest.Snapshots) <= dm.maxSnapshots {
		return
	}
	sort.Slice(dm.manifest.Snapshots, func(i, j int) bool {
		return dm.manifest.Snapshots[i].CreatedAt > dm.manifest.Snapshots[j].CreatedAt
	})
	kept := make([]DictSnapshot, 0, dm.maxSnapshots)
	for i, s := range dm.manifest.Snapshots {
		if i < dm.maxSnapshots || s.ID == dm.manifest.ActiveID {
			kept = append(kept, s)
		} else {
			_ = os.Remove(filepath.Join(dm.snapDir, s.FileName))
		}
	}
	dm.manifest.Snapshots = kept
}

// Rollback restores a specific snapshotID (or the most recent previous healthy snapshot
// when snapshotID is empty), verifies its SHA-256 checksum, replaces hotwords.tsv,
// and immediately reloads Engine indices so bad hotwords disappear live.
func (dm *DictManager) Rollback(snapshotID string) (DictSnapshot, error) {
	dm.mu.Lock()
	defer dm.mu.Unlock()

	if len(dm.manifest.Snapshots) == 0 {
		return DictSnapshot{}, ErrNoRollbackTarget
	}

	var target *DictSnapshot
	if strings.TrimSpace(snapshotID) == "" {
		// Pick newest snapshot that is NOT the currently active ID
		ordered := make([]DictSnapshot, len(dm.manifest.Snapshots))
		copy(ordered, dm.manifest.Snapshots)
		sort.Slice(ordered, func(i, j int) bool {
			return ordered[i].CreatedAt > ordered[j].CreatedAt
		})
		for i := range ordered {
			if ordered[i].ID != dm.manifest.ActiveID {
				target = &ordered[i]
				break
			}
		}
		if target == nil {
			return DictSnapshot{}, ErrNoRollbackTarget
		}
	} else {
		for i := range dm.manifest.Snapshots {
			if dm.manifest.Snapshots[i].ID == snapshotID {
				cp := dm.manifest.Snapshots[i]
				target = &cp
				break
			}
		}
		if target == nil {
			return DictSnapshot{}, ErrSnapshotNotFound
		}
	}

	snapPath := filepath.Join(dm.snapDir, target.FileName)
	entries, digest, err := ValidateHotwordsFile(snapPath)
	if err != nil {
		return DictSnapshot{}, fmt.Errorf("%w: %v", ErrCorruptSnapshot, err)
	}
	if target.SHA256 != "" && !strings.EqualFold(digest, target.SHA256) {
		return DictSnapshot{}, fmt.Errorf("%w: expected %s got %s", ErrCorruptSnapshot, target.SHA256, digest)
	}

	if err := atomicCopyFile(snapPath, dm.activePath); err != nil {
		return DictSnapshot{}, err
	}
	if dm.eng != nil {
		dm.eng.ReplaceHotwords(entries)
	}
	dm.manifest.ActiveID = target.ID
	dm.manifest.UpdatedAt = dm.nowFn().UTC().Format(time.RFC3339)
	_ = dm.saveManifestLocked()
	return *target, nil
}

// RollbackToBuiltin clears active hotwords and restores the pure built-in dictionary
// (preserving user_dict.json learned frequencies and custom words).
func (dm *DictManager) RollbackToBuiltin() error {
	dm.mu.Lock()
	defer dm.mu.Unlock()
	_ = os.Remove(dm.activePath)
	if dm.eng != nil {
		dm.eng.ReplaceHotwords(nil)
	}
	dm.manifest.ActiveID = "builtin"
	dm.manifest.UpdatedAt = dm.nowFn().UTC().Format(time.RFC3339)
	return dm.saveManifestLocked()
}

// UpdateFromURL downloads a hotwords file to a temp path, validates it, and applies it atomically.
// Download errors or invalid payloads never overwrite the active dictionary.
func (dm *DictManager) UpdateFromURL(cfg config.Config) (DictSnapshot, error) {
	url := cfg.DictUpdate.SourceURL
	if url == "" {
		url = DefaultDictSourceURL
	}
	if err := os.MkdirAll(dm.dataDir, 0o755); err != nil {
		return DictSnapshot{}, err
	}
	tmp := filepath.Join(dm.dataDir, "hotwords.download.tmp")
	defer os.Remove(tmp)
	if err := downloadToFile(url, tmp); err != nil {
		return DictSnapshot{}, err
	}
	return dm.ApplyFromFile(tmp, url)
}

// LoadActive loads the persisted hotwords.tsv into Engine if present and valid.
func (dm *DictManager) LoadActive() (int, error) {
	entries, _, err := ValidateHotwordsFile(dm.activePath)
	if err != nil {
		return 0, err
	}
	if dm.eng != nil {
		return dm.eng.ReplaceHotwords(entries), nil
	}
	return len(entries), nil
}

func StartDictUpdater(cfgMgr *config.Manager, eng *engine.Engine, dataDir string) *DictManager {
	dm := NewDictManager(eng, dataDir)
	go func() {
		time.Sleep(30 * time.Second)
		for {
			cfg := cfgMgr.Get()
			if cfg.DictUpdate.Enabled && !cfg.Privacy.PrivacyMode {
				interval := time.Duration(cfg.DictUpdate.IntervalDays) * 24 * time.Hour
				if interval <= 0 {
					interval = 7 * 24 * time.Hour
				}
				last, _ := time.Parse(time.RFC3339, cfg.DictUpdate.LastCheck)
				if time.Since(last) >= interval || last.IsZero() {
					if snap, err := dm.UpdateFromURL(cfg); err != nil {
						log.Printf("[JOVQO] 词库更新失败（已保留现有健康词库，不影响输入）: %v", err)
					} else {
						log.Printf("[JOVQO] 热词词库已更新并快照 %s（%d 条）", snap.ID, snap.EntryCount)
						now := time.Now().Format(time.RFC3339)
						_ = cfgMgr.Mutate(func(c *config.Config) { c.DictUpdate.LastCheck = now })
					}
				} else if n, err := dm.LoadActive(); err == nil && n > 0 {
					log.Printf("[JOVQO] 热词词库已加载 %d 条", n)
				}
			}
			time.Sleep(6 * time.Hour)
		}
	}()
	return dm
}

func downloadToFile(url, dst string) error {
	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return &httpError{resp.Status}
	}
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, io.LimitReader(resp.Body, maxHotwordFileBytes)); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func copyDictFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func atomicCopyFile(src, dst string) error {
	tmp := dst + ".tmp"
	if err := copyDictFile(src, tmp); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

type httpError struct{ s string }

func (e *httpError) Error() string { return e.s }

func loadHotwords(cache string) ([]data.DictEntry, error) {
	entries, _, err := ValidateHotwordsFile(cache)
	return entries, err
}
