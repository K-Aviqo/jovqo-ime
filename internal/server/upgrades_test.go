package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"jovqo-ime/internal/config"
	"jovqo-ime/internal/data"
	"jovqo-ime/internal/engine"
	"jovqo-ime/internal/modules"
	"jovqo-ime/internal/platform"
)

func newUpgradesTestApp(t *testing.T) *App {
	t.Helper()
	dir := t.TempDir()
	cfgMgr, err := config.NewManager(dir)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	ds, err := data.LoadAll()
	if err != nil {
		t.Fatalf("LoadAll: %v", err)
	}
	eng, err := engine.NewEngine(ds, dir)
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	priv := modules.NewPrivacyGuard()
	cloud := modules.NewCloudLexicon(ds, priv)
	eng.SetCloudQuerier(cloud)
	clip := modules.NewClipboardManager(dir)
	return &App{
		CfgMgr:      cfgMgr,
		Engine:      eng,
		DictMgr:     modules.NewDictManager(eng, dir),
		Handwriting: modules.NewHandwritingRecognizer(ds.StrokeEntries),
		Clipboard:   clip,
		Cloud:       cloud,
		Sync:        modules.NewSyncManager(cfgMgr, eng, priv),
		Emoji:       modules.NewEmojiCatalog(ds),
		Voice:       modules.NewVoiceProcessor(priv),
		Privacy:     priv,
		Bridge: platform.NewBridge(platform.Deps{
			CfgMgr:    cfgMgr,
			Engine:    eng,
			Clipboard: clip,
			Privacy:   priv,
		}),
	}
}

func TestDictRollbackAndEmojiFallbackEndpoints(t *testing.T) {
	app := newUpgradesTestApp(t)
	h := app.Handler()

	// 1. Apply two hotword versions via DictMgr, then query snapshots & rollback via HTTP API
	dir := app.CfgMgr.DataDir()
	v1 := filepath.Join(dir, "v1.yaml")
	v2 := filepath.Join(dir, "v2.yaml")
	_ = os.WriteFile(v1, []byte("---\n...\n快照词甲\tkuai zhao ci jia\t90000\n"), 0o600)
	_ = os.WriteFile(v2, []byte("---\n...\n快照词乙\tkuai zhao ci yi\t90000\n"), 0o600)

	snap1, err := app.dictManager().ApplyFromFile(v1, "test://v1")
	if err != nil {
		t.Fatalf("ApplyFromFile v1: %v", err)
	}
	if _, err := app.dictManager().ApplyFromFile(v2, "test://v2"); err != nil {
		t.Fatalf("ApplyFromFile v2: %v", err)
	}

	// GET /api/dict/snapshots
	req := httptest.NewRequest(http.MethodGet, "/api/dict/snapshots", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/dict/snapshots status=%d body=%s", rec.Code, rec.Body.String())
	}
	var snapResp struct {
		ActiveID  string `json:"active_id"`
		Snapshots []struct {
			ID string `json:"id"`
		} `json:"snapshots"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &snapResp); err != nil {
		t.Fatalf("decode snapshots: %v", err)
	}
	if len(snapResp.Snapshots) < 2 {
		t.Fatalf("expected >= 2 snapshots, got %+v", snapResp)
	}

	// POST /api/dict/rollback (default rolls back to previous snapshot snap1)
	req = httptest.NewRequest(http.MethodPost, "/api/dict/rollback", bytes.NewBufferString(`{}`))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/dict/rollback status=%d body=%s", rec.Code, rec.Body.String())
	}
	var rbResp struct {
		OK       bool   `json:"ok"`
		ActiveID string `json:"active_id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &rbResp)
	if !rbResp.OK || rbResp.ActiveID != snap1.ID {
		t.Fatalf("expected rollback active_id=%s, got %+v", snap1.ID, rbResp)
	}

	// GET /api/emoji/fallback?emoji=🥹&mode=classic
	req = httptest.NewRequest(http.MethodGet, "/api/emoji/fallback?emoji=%F0%9F%A5%B9&mode=classic", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/emoji/fallback status=%d", rec.Code)
	}
	var fbResp struct {
		Output   string `json:"output"`
		Degraded bool   `json:"degraded"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &fbResp)
	if fbResp.Output != "😢" || !fbResp.Degraded {
		t.Fatalf("expected 🥹 -> 😢 degraded, got %+v", fbResp)
	}

	// GET /api/emoji/search?q=nonexistent_xyz&mode=kaomoji -> kaomoji fallback
	req = httptest.NewRequest(http.MethodGet, "/api/emoji/search?q=nonexistent_xyz&mode=kaomoji", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/emoji/search status=%d", rec.Code)
	}
	var srResp struct {
		Items        []string `json:"items"`
		UsedFallback bool     `json:"used_fallback"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &srResp)
	if !srResp.UsedFallback || len(srResp.Items) == 0 {
		t.Fatalf("expected non-empty kaomoji fallback, got %+v", srResp)
	}
}
