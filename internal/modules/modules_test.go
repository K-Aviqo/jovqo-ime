package modules

import (
	"testing"

	"jovqo-ime/internal/config"
	"jovqo-ime/internal/data"
	"jovqo-ime/internal/engine"
)

func TestHandwritingRecognizer(t *testing.T) {
	ds, err := data.LoadAll()
	if err != nil {
		t.Fatalf("LoadAll: %v", err)
	}
	hr := NewHandwritingRecognizer(ds.StrokeEntries)

	// Draw "一" (single horizontal stroke)
	res := hr.Recognize([]Stroke{{{X: 20, Y: 100}, {X: 120, Y: 100}, {X: 220, Y: 102}}}, 8)
	if res.DetectedStrokes != "h" || len(res.Candidates) == 0 || res.Candidates[0].Char != "一" {
		t.Fatalf("expected 一 for horizontal stroke, got seq=%q cands=%+v", res.DetectedStrokes, res.Candidates)
	}

	// Draw "十" (horizontal then vertical crossing)
	res = hr.Recognize([]Stroke{
		{{X: 30, Y: 110}, {X: 120, Y: 110}, {X: 210, Y: 110}},
		{{X: 120, Y: 20}, {X: 120, Y: 110}, {X: 120, Y: 210}},
	}, 8)
	foundShi := false
	for _, c := range res.Candidates[:min(4, len(res.Candidates))] {
		if c.Char == "十" {
			foundShi = true
			break
		}
	}
	if !foundShi {
		t.Fatalf("expected 十 in top 4, got seq=%q cands=%+v", res.DetectedStrokes, res.Candidates)
	}

	// Draw "人" (撇 then 捺 touching near top)
	res = hr.Recognize([]Stroke{
		{{X: 120, Y: 30}, {X: 90, Y: 110}, {X: 50, Y: 190}},
		{{X: 110, Y: 70}, {X: 150, Y: 130}, {X: 195, Y: 190}},
	}, 8)
	foundRen := false
	for _, c := range res.Candidates[:min(4, len(res.Candidates))] {
		if c.Char == "人" {
			foundRen = true
			break
		}
	}
	if !foundRen {
		t.Fatalf("expected 人 in top 4, got seq=%q cands=%+v", res.DetectedStrokes, res.Candidates)
	}

	// Draw "口" (竖, 横折, 横)
	res = hr.Recognize([]Stroke{
		{{X: 60, Y: 50}, {X: 60, Y: 120}, {X: 60, Y: 180}},
		{{X: 60, Y: 50}, {X: 170, Y: 50}, {X: 170, Y: 115}, {X: 170, Y: 180}},
		{{X: 60, Y: 180}, {X: 120, Y: 180}, {X: 170, Y: 180}},
	}, 8)
	foundKou := false
	for _, c := range res.Candidates[:min(4, len(res.Candidates))] {
		if c.Char == "口" {
			foundKou = true
			break
		}
	}
	if !foundKou {
		t.Fatalf("expected 口 in top 4, got seq=%q cands=%+v", res.DetectedStrokes, res.Candidates)
	}
}

func TestClipboardPrivacyAndSecretFilter(t *testing.T) {
	cm := NewClipboardManager(t.TempDir())
	cfg := *config.DefaultConfig()

	// Normal entry works
	if !cm.Record("深松绿界面主题", "Notepad", cfg) {
		t.Fatalf("expected normal clipboard record to succeed")
	}
	// Sensitive API key must be filtered
	if cm.Record("sk-1234567890abcdefghijklmnop", "Terminal", cfg) {
		t.Fatalf("expected sensitive API key to be filtered out")
	}
	// Privacy mode pauses clipboard capture
	cfg.Privacy.PrivacyMode = true
	if cm.Record("机密会议纪要", "Word", cfg) {
		t.Fatalf("expected clipboard capture to pause in Privacy Mode")
	}
}

func TestEncryptedSyncAndFolderMerge(t *testing.T) {
	ds, err := data.LoadAll()
	if err != nil {
		t.Fatalf("LoadAll: %v", err)
	}
	dir1 := t.TempDir()
	dir2 := t.TempDir()
	syncDir := t.TempDir()

	cm1, _ := config.NewManager(dir1)
	eng1, _ := engine.NewEngine(ds, dir1)
	pg1 := NewPrivacyGuard()
	sm1 := NewSyncManager(cm1, eng1, pg1)

	// Device 1 learns a word & adds a phrase
	eng1.Learn("你好", "液态金", "ye tai jin", cm1.Get())
	_ = cm1.Mutate(func(c *config.Config) {
		c.QuickPhrases = append(c.QuickPhrases, config.QuickPhrase{
			ID: "qp-custom", Trigger: "mytest", Content: "同步测试成功", Category: "测试", Enabled: true,
		})
	})

	// Export encrypted bundle
	raw, enc, err := sm1.ExportBundle("jovqo-secret-pass")
	if err != nil || !enc {
		t.Fatalf("ExportBundle failed: enc=%v err=%v", enc, err)
	}

	// Device 2 tries wrong passphrase -> must fail
	cm2, _ := config.NewManager(dir2)
	eng2, _ := engine.NewEngine(ds, dir2)
	sm2 := NewSyncManager(cm2, eng2, NewPrivacyGuard())
	if _, err := sm2.ImportBundle(raw, "wrong-pass"); err == nil {
		t.Fatalf("expected wrong passphrase to fail decryption")
	}

	// Correct passphrase succeeds and merges cleanly
	res, err := sm2.ImportBundle(raw, "jovqo-secret-pass")
	if err != nil || res.MergedWords == 0 || res.MergedPhrases == 0 {
		t.Fatalf("ImportBundle failed: res=%+v err=%v", res, err)
	}

	// Local folder sync roundtrip
	if _, err := sm1.SyncLocalFolder(syncDir, "folder-pass"); err != nil {
		t.Fatalf("SyncLocalFolder push failed: %v", err)
	}
	if _, err := sm2.SyncLocalFolder(syncDir, "folder-pass"); err != nil {
		t.Fatalf("SyncLocalFolder pull failed: %v", err)
	}

	// Privacy mode hard blocks WebDAV
	_ = cm1.Mutate(func(c *config.Config) {
		c.Privacy.PrivacyMode = true
		c.Sync.WebDAVURL = "https://example.invalid/dav"
	})
	if _, err := sm1.SyncWebDAV("pass"); err == nil {
		t.Fatalf("expected WebDAV sync to be blocked in Privacy Mode")
	}
	rep := pg1.Report(cm1.Get())
	if rep["telemetry_packets_sent"] != 0 {
		t.Fatalf("telemetry packets sent must always be 0")
	}
}

func TestEmojiAndVoicePostProcess(t *testing.T) {
	ds, err := data.LoadAll()
	if err != nil {
		t.Fatalf("LoadAll: %v", err)
	}
	ec := NewEmojiCatalog(ds)
	hits := ec.Search("开心")
	if len(hits) == 0 {
		t.Fatalf("expected emoji search results for 开心")
	}
	ec.RecordUse("🌲")
	if ec.Categories()[0].Items[0] != "🌲" {
		t.Fatalf("expected recent emoji to move to front")
	}

	vp := NewVoiceProcessor(NewPrivacyGuard())
	cfg := *config.DefaultConfig()
	got := vp.PostProcessText("你好逗号欢迎使用JOVQO句号", cfg)
	if got != "你好，欢迎使用JOVQO。" {
		t.Fatalf("unexpected voice post-process: %q", got)
	}
}
