package modules

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"jovqo-ime/internal/config"
	"jovqo-ime/internal/engine"
)

const syncMagic = "JOVQOENC1"

// SyncBundle represents a portable user dictionary + quick phrases + preferences package.
type SyncBundle struct {
	FormatVersion int                  `json:"format_version"`
	Brand         string               `json:"brand"`
	Author        string               `json:"author"`
	ExportedAt    string               `json:"exported_at"`
	UserDict      engine.UserDictData  `json:"user_dict"`
	QuickPhrases  []config.QuickPhrase `json:"quick_phrases"`
	Fuzzy         config.FuzzyConfig   `json:"fuzzy"`
	Theme         config.ThemeConfig   `json:"theme"`
}

// SyncResult summarizes the outcome of a sync or import operation.
type SyncResult struct {
	Success       bool   `json:"success"`
	Mode          string `json:"mode"`
	MergedWords   int    `json:"merged_words"`
	MergedPhrases int    `json:"merged_phrases"`
	Encrypted     bool   `json:"encrypted"`
	Timestamp     string `json:"timestamp"`
	Message       string `json:"message"`
}

// SyncManager handles encrypted `.jovqo` export/import, local sync folder merge, and WebDAV sync.
type SyncManager struct {
	cfgMgr  *config.Manager
	eng     *engine.Engine
	privacy *PrivacyGuard
}

// NewSyncManager constructs the sync manager.
func NewSyncManager(cfgMgr *config.Manager, eng *engine.Engine, privacy *PrivacyGuard) *SyncManager {
	return &SyncManager{cfgMgr: cfgMgr, eng: eng, privacy: privacy}
}

// ExportBundle builds a portable SyncBundle and optionally encrypts it with AES-256-GCM.
func (sm *SyncManager) ExportBundle(passphrase string) ([]byte, bool, error) {
	cfg := sm.cfgMgr.Get()
	bundle := SyncBundle{
		FormatVersion: 1,
		Brand:         config.BrandName,
		Author:        config.AuthorName,
		ExportedAt:    time.Now().Format(time.RFC3339),
		UserDict:      sm.eng.ExportUserDict(),
		QuickPhrases:  cfg.QuickPhrases,
		Fuzzy:         cfg.Fuzzy,
		Theme:         cfg.Theme,
	}
	plain, err := json.MarshalIndent(bundle, "", "  ")
	if err != nil {
		return nil, false, err
	}
	if strings.TrimSpace(passphrase) == "" {
		return plain, false, nil
	}
	enc, err := encryptAESGCM(plain, passphrase)
	if err != nil {
		return nil, false, err
	}
	return enc, true, nil
}

// ImportBundle decrypts (if encrypted) and merges an incoming `.jovqo` bundle conflict-free.
func (sm *SyncManager) ImportBundle(raw []byte, passphrase string) (SyncResult, error) {
	plain := raw
	encrypted := false
	if bytes.HasPrefix(raw, []byte(syncMagic)) {
		encrypted = true
		if strings.TrimSpace(passphrase) == "" {
			return SyncResult{}, errors.New("此词库包已使用 AES-256-GCM 加密，请输入解密口令")
		}
		var err error
		plain, err = decryptAESGCM(raw, passphrase)
		if err != nil {
			return SyncResult{}, errors.New("解密失败：口令错误或文件已损坏")
		}
	}

	var bundle SyncBundle
	if err := json.Unmarshal(plain, &bundle); err != nil {
		return SyncResult{}, fmt.Errorf("词库包格式无效: %w", err)
	}

	mergedWords := sm.eng.MergeUserDict(bundle.UserDict)
	mergedPhrases := 0
	if len(bundle.QuickPhrases) > 0 {
		_ = sm.cfgMgr.Mutate(func(c *config.Config) {
			exist := make(map[string]bool, len(c.QuickPhrases))
			for _, qp := range c.QuickPhrases {
				exist[qp.Trigger+"\t"+qp.Content] = true
			}
			for _, inQP := range bundle.QuickPhrases {
				key := inQP.Trigger + "\t" + inQP.Content
				if !exist[key] && inQP.Trigger != "" && inQP.Content != "" {
					c.QuickPhrases = append(c.QuickPhrases, inQP)
					exist[key] = true
					mergedPhrases++
				}
			}
			c.Sync.LastSyncAt = time.Now().Format("2006-01-02 15:04:05")
		})
	}

	return SyncResult{
		Success:       true,
		Mode:          "import",
		MergedWords:   mergedWords,
		MergedPhrases: mergedPhrases,
		Encrypted:     encrypted,
		Timestamp:     time.Now().Format("2006-01-02 15:04:05"),
		Message:       fmt.Sprintf("已合并 %d 条用户词频/联想与 %d 条快捷短语", mergedWords, mergedPhrases),
	}, nil
}

// SyncLocalFolder performs two-way merge synchronization with a user-selected folder (OneDrive/Dropbox/iCloud/LAN).
func (sm *SyncManager) SyncLocalFolder(folder, passphrase string) (SyncResult, error) {
	folder = strings.TrimSpace(folder)
	if folder == "" {
		return SyncResult{}, errors.New("请先指定本地同步目录（如 OneDrive / Dropbox 文件夹）")
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return SyncResult{}, fmt.Errorf("无法访问同步目录: %w", err)
	}

	target := filepath.Join(folder, "jovqo-sync.jovqo")
	mergedWords := 0
	mergedPhrases := 0

	// 1. Pull & merge if remote file exists
	if raw, err := os.ReadFile(target); err == nil && len(raw) > 0 {
		impRes, err := sm.ImportBundle(raw, passphrase)
		if err != nil {
			return SyncResult{}, err
		}
		mergedWords = impRes.MergedWords
		mergedPhrases = impRes.MergedPhrases
	}

	// 2. Push merged local state back atomically
	outBytes, encrypted, err := sm.ExportBundle(passphrase)
	if err != nil {
		return SyncResult{}, err
	}
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, outBytes, 0o600); err != nil {
		return SyncResult{}, err
	}
	if err := os.Rename(tmp, target); err != nil {
		return SyncResult{}, err
	}

	now := time.Now().Format("2006-01-02 15:04:05")
	_ = sm.cfgMgr.Mutate(func(c *config.Config) {
		c.Sync.SyncFolder = folder
		c.Sync.LastSyncAt = now
	})

	return SyncResult{
		Success:       true,
		Mode:          "folder",
		MergedWords:   mergedWords,
		MergedPhrases: mergedPhrases,
		Encrypted:     encrypted,
		Timestamp:     now,
		Message:       fmt.Sprintf("本地目录双向同步完成：%s（合入 %d 词条 / %d 短语）", target, mergedWords, mergedPhrases),
	}, nil
}

// SyncWebDAV synchronizes the `.jovqo` bundle over WebDAV (strictly guarded by PrivacyGuard).
func (sm *SyncManager) SyncWebDAV(passphrase string) (SyncResult, error) {
	cfg := sm.cfgMgr.Get()
	urlStr := strings.TrimSpace(cfg.Sync.WebDAVURL)
	if urlStr == "" {
		return SyncResult{}, errors.New("请先填写 WebDAV 同步地址")
	}
	if !strings.HasSuffix(urlStr, ".jovqo") {
		urlStr = strings.TrimRight(urlStr, "/") + "/jovqo-sync.jovqo"
	}

	allowed, reason := sm.privacy.AllowOutbound(cfg, "webdav_sync", urlStr)
	if !allowed {
		return SyncResult{}, errors.New(reason)
	}

	client := &http.Client{Timeout: 12 * time.Second}
	mergedWords := 0
	mergedPhrases := 0

	// 1. GET existing remote bundle (404 is normal on first sync)
	reqGet, err := http.NewRequest(http.MethodGet, urlStr, nil)
	if err != nil {
		return SyncResult{}, err
	}
	if cfg.Sync.WebDAVUser != "" {
		reqGet.SetBasicAuth(cfg.Sync.WebDAVUser, cfg.Sync.WebDAVPass)
	}
	resp, err := client.Do(reqGet)
	if err != nil {
		return SyncResult{}, fmt.Errorf("WebDAV 连接失败: %w", err)
	}
	if resp.StatusCode == http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 8*1024*1024))
		resp.Body.Close()
		if len(body) > 0 {
			impRes, err := sm.ImportBundle(body, passphrase)
			if err != nil {
				return SyncResult{}, err
			}
			mergedWords = impRes.MergedWords
			mergedPhrases = impRes.MergedPhrases
		}
	} else {
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			return SyncResult{}, fmt.Errorf("WebDAV 拉取返回 HTTP %d", resp.StatusCode)
		}
	}

	// 2. PUT merged bundle back
	outBytes, encrypted, err := sm.ExportBundle(passphrase)
	if err != nil {
		return SyncResult{}, err
	}
	reqPut, err := http.NewRequest(http.MethodPut, urlStr, bytes.NewReader(outBytes))
	if err != nil {
		return SyncResult{}, err
	}
	reqPut.Header.Set("Content-Type", "application/octet-stream")
	if cfg.Sync.WebDAVUser != "" {
		reqPut.SetBasicAuth(cfg.Sync.WebDAVUser, cfg.Sync.WebDAVPass)
	}
	respPut, err := client.Do(reqPut)
	if err != nil {
		return SyncResult{}, fmt.Errorf("WebDAV 上传失败: %w", err)
	}
	respPut.Body.Close()
	if respPut.StatusCode < 200 || respPut.StatusCode >= 300 {
		return SyncResult{}, fmt.Errorf("WebDAV 上传返回 HTTP %d", respPut.StatusCode)
	}

	now := time.Now().Format("2006-01-02 15:04:05")
	_ = sm.cfgMgr.Mutate(func(c *config.Config) {
		c.Sync.LastSyncAt = now
	})

	return SyncResult{
		Success:       true,
		Mode:          "webdav",
		MergedWords:   mergedWords,
		MergedPhrases: mergedPhrases,
		Encrypted:     encrypted,
		Timestamp:     now,
		Message:       fmt.Sprintf("WebDAV 同步成功（合入 %d 词条 / %d 短语）", mergedWords, mergedPhrases),
	}, nil
}

func encryptAESGCM(plaintext []byte, passphrase string) ([]byte, error) {
	key := sha256.Sum256([]byte("JOVQO-IME-SYNC-V1::" + passphrase))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	sealed := gcm.Seal(nil, nonce, plaintext, []byte(syncMagic))
	out := make([]byte, 0, len(syncMagic)+len(nonce)+len(sealed))
	out = append(out, []byte(syncMagic)...)
	out = append(out, nonce...)
	out = append(out, sealed...)
	return out, nil
}

func decryptAESGCM(ciphertext []byte, passphrase string) ([]byte, error) {
	if !bytes.HasPrefix(ciphertext, []byte(syncMagic)) {
		return nil, errors.New("invalid magic header")
	}
	key := sha256.Sum256([]byte("JOVQO-IME-SYNC-V1::" + passphrase))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	rest := ciphertext[len(syncMagic):]
	ns := gcm.NonceSize()
	if len(rest) < ns {
		return nil, errors.New("ciphertext too short")
	}
	nonce := rest[:ns]
	data := rest[ns:]
	return gcm.Open(nil, nonce, data, []byte(syncMagic))
}
