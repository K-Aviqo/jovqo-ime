package modules

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"jovqo-ime/internal/config"
)

// ClipboardItem represents one captured entry in the clipboard history.
type ClipboardItem struct {
	ID        string `json:"id"`
	Text      string `json:"text"`
	Preview   string `json:"preview"`
	Source    string `json:"source"`
	Pinned    bool   `json:"pinned"`
	CreatedAt string `json:"created_at"`
	CharCount int    `json:"char_count"`
}

// ClipboardManager manages local clipboard history with deduplication, pinning,
// sensitive-secret filtering, and Privacy Mode auto-pause.
type ClipboardManager struct {
	mu       sync.RWMutex
	items    []ClipboardItem
	filePath string
}

var sensitivePatterns = []*regexp.Regexp{
	regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----`),
	regexp.MustCompile(`\b(sk-[A-Za-z0-9]{20,}|ghp_[A-Za-z0-9]{24,}|AIza[0-9A-Za-z_-]{30,}|xox[baprs]-[0-9A-Za-z-]{10,})\b`),
	regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{12,}\.[A-Za-z0-9_-]{12,}\.[A-Za-z0-9_-]{12,}\b`),
}

// NewClipboardManager initializes persistent clipboard history storage.
func NewClipboardManager(dataDir string) *ClipboardManager {
	cm := &ClipboardManager{
		filePath: filepath.Join(dataDir, "clipboard_history.json"),
		items:    make([]ClipboardItem, 0, 64),
	}
	_ = cm.load()
	if len(cm.items) == 0 {
		// Seed helpful welcome snippet on first run
		cm.items = []ClipboardItem{
			{
				ID:        hashID("JOVQO 中文输入法 — 深绿 · JOVQO"),
				Text:      "JOVQO 中文输入法 — 深绿 · JOVQO",
				Preview:   "JOVQO 中文输入法 — 深绿 · JOVQO",
				Source:    "JOVQO 欢迎提示",
				Pinned:    true,
				CreatedAt: time.Now().Format("2006-01-02 15:04:05"),
				CharCount: len([]rune("JOVQO 中文输入法 — 深绿 · JOVQO")),
			},
		}
	}
	return cm
}

func hashID(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:8])
}

func isSensitiveText(s string) bool {
	for _, rx := range sensitivePatterns {
		if rx.MatchString(s) {
			return true
		}
	}
	return false
}

// Record stores a new clipboard text entry if enabled and not blocked by Privacy Mode.
func (cm *ClipboardManager) Record(text, source string, cfg config.Config) bool {
	if !cfg.ClipboardEnable {
		return false
	}
	if cfg.Privacy.PrivacyMode && cfg.Privacy.PauseClipInPriv {
		return false
	}
	cleaned := strings.TrimSpace(text)
	if cleaned == "" || len(cleaned) > 65536 {
		return false
	}
	if cfg.Privacy.FilterSensitiveClip && isSensitiveText(cleaned) {
		return false
	}

	id := hashID(cleaned)
	preview := cleaned
	if runes := []rune(preview); len(runes) > 120 {
		preview = string(runes[:120]) + "…"
	}
	preview = strings.ReplaceAll(strings.ReplaceAll(preview, "\r", ""), "\n", " ↵ ")

	cm.mu.Lock()
	pinned := false
	// Deduplicate: preserve pin state and move to top
	for i, it := range cm.items {
		if it.ID == id {
			pinned = it.Pinned
			cm.items = append(cm.items[:i], cm.items[i+1:]...)
			break
		}
	}
	entry := ClipboardItem{
		ID:        id,
		Text:      cleaned,
		Preview:   preview,
		Source:    source,
		Pinned:    pinned,
		CreatedAt: time.Now().Format("2006-01-02 15:04:05"),
		CharCount: len([]rune(cleaned)),
	}
	cm.items = append([]ClipboardItem{entry}, cm.items...)
	cm.sortAndTrim(cfg.ClipboardMaxItems)
	cm.mu.Unlock()
	_ = cm.save()
	return true
}

func (cm *ClipboardManager) sortAndTrim(maxItems int) {
	if maxItems <= 0 {
		maxItems = 120
	}
	var pinned, normal []ClipboardItem
	for _, it := range cm.items {
		if it.Pinned {
			pinned = append(pinned, it)
		} else {
			normal = append(normal, it)
		}
	}
	if len(pinned)+len(normal) > maxItems {
		allow := maxItems - len(pinned)
		if allow < 0 {
			allow = 0
		}
		if len(normal) > allow {
			normal = normal[:allow]
		}
	}
	cm.items = append(pinned, normal...)
}

// List returns clipboard items filtered by optional keyword query.
func (cm *ClipboardManager) List(query string) []ClipboardItem {
	cm.mu.RLock()
	defer cm.mu.RUnlock()
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]ClipboardItem, 0, len(cm.items))
	for _, it := range cm.items {
		if q == "" || strings.Contains(strings.ToLower(it.Text), q) || strings.Contains(strings.ToLower(it.Source), q) {
			out = append(out, it)
		}
	}
	return out
}

// TogglePin flips the pinned status of an item.
func (cm *ClipboardManager) TogglePin(id string) bool {
	cm.mu.Lock()
	found := false
	for i := range cm.items {
		if cm.items[i].ID == id {
			cm.items[i].Pinned = !cm.items[i].Pinned
			found = true
			break
		}
	}
	if found {
		cm.sortAndTrim(500)
	}
	cm.mu.Unlock()
	if found {
		_ = cm.save()
	}
	return found
}

// Delete removes one clipboard item by ID.
func (cm *ClipboardManager) Delete(id string) bool {
	cm.mu.Lock()
	found := false
	for i := range cm.items {
		if cm.items[i].ID == id {
			cm.items = append(cm.items[:i], cm.items[i+1:]...)
			found = true
			break
		}
	}
	cm.mu.Unlock()
	if found {
		_ = cm.save()
	}
	return found
}

// Clear removes all unpinned items (or all items if includePinned is true).
func (cm *ClipboardManager) Clear(includePinned bool) {
	cm.mu.Lock()
	if includePinned {
		cm.items = nil
	} else {
		var kept []ClipboardItem
		for _, it := range cm.items {
			if it.Pinned {
				kept = append(kept, it)
			}
		}
		cm.items = kept
	}
	cm.mu.Unlock()
	_ = cm.save()
}

func (cm *ClipboardManager) load() error {
	raw, err := os.ReadFile(cm.filePath)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, &cm.items)
}

func (cm *ClipboardManager) save() error {
	cm.mu.RLock()
	raw, err := json.MarshalIndent(cm.items, "", "  ")
	cm.mu.RUnlock()
	if err != nil {
		return err
	}
	tmp := cm.filePath + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, cm.filePath)
}
