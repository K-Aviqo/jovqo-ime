package modules

import (
	"bufio"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"jovqo-ime/internal/config"
	"jovqo-ime/internal/data"
	"jovqo-ime/internal/engine"
)

// Hotword dictionary auto-update (download-only).
// Source: rime-ice (https://github.com/iDvel/rime-ice), GPL-3.0-or-later.
// Never uploads user input. Failure keeps the built-in dictionary.
// User-learned frequencies live in user_dict.json and are untouched.
const DefaultDictSourceURL = "https://raw.githubusercontent.com/iDvel/rime-ice/main/cn_dicts/ext.dict.yaml"

func StartDictUpdater(cfgMgr *config.Manager, eng *engine.Engine, dataDir string) {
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
				cache := filepath.Join(dataDir, "hotwords.tsv")
				if time.Since(last) >= interval || last.IsZero() {
					if err := downloadHotwords(cfg, cache); err != nil {
						log.Printf("[JOVQO] 词库更新失败（不影响输入）: %v", err)
					} else {
						now := time.Now().Format(time.RFC3339)
						_ = cfgMgr.Mutate(func(c *config.Config) { c.DictUpdate.LastCheck = now })
					}
				}
				if entries, err := loadHotwords(cache); err == nil && len(entries) > 0 {
					log.Printf("[JOVQO] 热词词库已加载 %d 条", eng.AddPinyinEntries(entries))
				}
			}
			time.Sleep(6 * time.Hour)
		}
	}()
}

func downloadHotwords(cfg config.Config, cache string) error {
	url := cfg.DictUpdate.SourceURL
	if url == "" {
		url = DefaultDictSourceURL
	}
	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return &httpError{resp.Status}
	}
	tmp := cache + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, io.LimitReader(resp.Body, 64<<20)); err != nil {
		f.Close()
		return err
	}
	f.Close()
	return os.Rename(tmp, cache)
}

type httpError struct{ s string }

func (e *httpError) Error() string { return e.s }

func loadHotwords(cache string) ([]data.DictEntry, error) {
	f, err := os.Open(cache)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []data.DictEntry
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 128*1024), 1024*1024)
	inBody := false
	for sc.Scan() {
		line := sc.Text()
		if line == "..." {
			inBody = true
			continue
		}
		if !inBody || line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) < 2 {
			continue
		}
		weight := 1000
		if len(parts) >= 3 {
			if w, err := strconv.Atoi(strings.TrimSpace(parts[2])); err == nil {
				weight = w
			}
		}
		out = append(out, data.DictEntry{Word: parts[0], Code: strings.TrimSpace(parts[1]), Weight: weight})
	}
	return out, sc.Err()
}
