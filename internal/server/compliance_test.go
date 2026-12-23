package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"jovqo-ime/internal/config"
	"jovqo-ime/internal/data"
	"jovqo-ime/internal/engine"
	"jovqo-ime/internal/modules"
	"jovqo-ime/internal/platform"
)

func TestCloudDefaultOffMigrationResetAndImmediateStop(t *testing.T) {
	// Mock online cloud endpoint counting every single HTTP call
	var hits int64
	mockCloud := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt64(&hits, 1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"candidates":["云端实测词"]}`))
	}))
	defer mockCloud.Close()

	// 1. Fresh install: Cloud MUST be OFF, 0 outbound calls
	dir := t.TempDir()
	cfgMgr, err := config.NewManager(dir)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	def := cfgMgr.Get()
	if def.Cloud.Enabled || def.Cloud.OnlineConsent || def.AutoStartWindows {
		t.Fatalf("fresh install must have Cloud.Enabled=false, OnlineConsent=false, AutoStart=false; got %+v", def.Cloud)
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
	bridge := platform.NewBridge(platform.Deps{CfgMgr: cfgMgr, Engine: eng, Clipboard: clip, Privacy: priv})

	app := &App{
		CfgMgr:      cfgMgr,
		Engine:      eng,
		Handwriting: modules.NewHandwritingRecognizer(ds.StrokeEntries),
		Clipboard:   clip,
		Cloud:       cloud,
		Sync:        modules.NewSyncManager(cfgMgr, eng, priv),
		Emoji:       modules.NewEmojiCatalog(ds),
		Voice:       modules.NewVoiceProcessor(priv),
		Privacy:     priv,
		Bridge:      bridge,
	}
	h := app.Handler()

	// Query under default config -> MUST emit 0 outbound calls
	rec := doReq(t, h, http.MethodPost, "/api/ime/query", map[string]string{"raw": "ceshiyunci"})
	if rec.Code != 200 {
		t.Fatalf("query failed: %d", rec.Code)
	}
	if atomic.LoadInt64(&hits) != 0 || cloud.OutboundCallCount() != 0 {
		t.Fatalf("expected 0 outbound calls when cloud default OFF, got hits=%d", atomic.LoadInt64(&hits))
	}

	// 2. Attempt enabling online cloud WITHOUT explicit OnlineConsent -> MUST be blocked/reverted, 0 outbound
	cfg := cfgMgr.Get()
	cfg.Cloud.Enabled = true
	cfg.Cloud.OnlineConsent = false
	cfg.Cloud.Provider = "custom_http"
	cfg.Cloud.CustomURL = mockCloud.URL
	rec = doReq(t, h, http.MethodPost, "/api/config", cfg)
	if rec.Code != 200 {
		t.Fatalf("config post failed: %d", rec.Code)
	}
	if cfgMgr.Get().Cloud.Enabled {
		t.Fatalf("cloud must not enable without explicit OnlineConsent")
	}
	doReq(t, h, http.MethodPost, "/api/ime/query", map[string]string{"raw": "wutongyiceshi"})
	if atomic.LoadInt64(&hits) != 0 {
		t.Fatalf("expected 0 outbound calls without consent, got %d", atomic.LoadInt64(&hits))
	}

	// 3. Explicit opt-in consent -> online cloud works and returns cloud candidate
	cfg = cfgMgr.Get()
	cfg.Cloud.Enabled = true
	cfg.Cloud.OnlineConsent = true
	cfg.Cloud.Provider = "custom_http"
	cfg.Cloud.CustomURL = mockCloud.URL
	rec = doReq(t, h, http.MethodPost, "/api/config", cfg)
	if rec.Code != 200 || !cfgMgr.Get().Cloud.Enabled || !cfgMgr.Get().Cloud.OnlineConsent {
		t.Fatalf("expected cloud enabled after explicit consent")
	}
	rec = doReq(t, h, http.MethodPost, "/api/ime/query", map[string]string{"raw": "ceshiyunci"})
	if atomic.LoadInt64(&hits) != 1 {
		t.Fatalf("expected exactly 1 single-shot outbound call after opt-in, got %d", atomic.LoadInt64(&hits))
	}
	var qr engine.QueryResult
	_ = json.Unmarshal(rec.Body.Bytes(), &qr)
	foundCloud := false
	for _, c := range qr.Candidates {
		if c.Text == "云端实测词" {
			foundCloud = true
			break
		}
	}
	if !foundCloud {
		t.Fatalf("expected cloud candidate 云端实测词 after opt-in, got %+v", qr.Candidates)
	}

	// 4. Disable cloud immediately -> 0 additional outbound calls, zero retries/prefetch
	cfg = cfgMgr.Get()
	cfg.Cloud.Enabled = false
	cfg.Cloud.OnlineConsent = false
	cfg.Cloud.Provider = "local_packs"
	doReq(t, h, http.MethodPost, "/api/config", cfg)

	doReq(t, h, http.MethodPost, "/api/ime/query", map[string]string{"raw": "guanbihouceshi"})
	if atomic.LoadInt64(&hits) != 1 {
		t.Fatalf("expected NO new outbound calls after disabling cloud, got total hits=%d", atomic.LoadInt64(&hits))
	}

	// 5. Re-enable with consent + enable Auto-Start -> Reset to Defaults -> Cloud OFF + AutoStart Clean
	cfg = cfgMgr.Get()
	cfg.Cloud.Enabled = true
	cfg.Cloud.OnlineConsent = true
	cfg.Cloud.Provider = "custom_http"
	cfg.Cloud.CustomURL = mockCloud.URL
	doReq(t, h, http.MethodPost, "/api/config", cfg)
	doReq(t, h, http.MethodPost, "/api/autostart", map[string]bool{"enable": true})

	rec = doReq(t, h, http.MethodPost, "/api/config/reset", nil)
	if rec.Code != 200 {
		t.Fatalf("reset failed: %d", rec.Code)
	}
	afterReset := cfgMgr.Get()
	if afterReset.Cloud.Enabled || afterReset.Cloud.OnlineConsent || afterReset.AutoStartWindows {
		t.Fatalf("reset must force Cloud OFF & AutoStart OFF, got cloud=%+v autostart=%v", afterReset.Cloud, afterReset.AutoStartWindows)
	}
	if !bridge.VerifyAutoStart().VerifiedClean {
		t.Fatalf("reset must verify zero auto-start residuals")
	}
	doReq(t, h, http.MethodPost, "/api/ime/query", map[string]string{"raw": "chongzhihouceshi"})
	if atomic.LoadInt64(&hits) != 1 {
		t.Fatalf("expected 0 new outbound calls after reset, got total hits=%d", atomic.LoadInt64(&hits))
	}

	// 6. Upgrade migration test: simulate legacy v1 config with Cloud.Enabled=true and no schema_version
	migDir := t.TempDir()
	legacyJSON := `{"version":"1.0.0","cloud":{"enabled":true,"provider":"custom_http","custom_url":"` + mockCloud.URL + `"}}`
	if err := os.WriteFile(filepath.Join(migDir, "config.json"), []byte(legacyJSON), 0o600); err != nil {
		t.Fatalf("write legacy config: %v", err)
	}
	migMgr, err := config.NewManager(migDir)
	if err != nil {
		t.Fatalf("migrated NewManager: %v", err)
	}
	migCfg := migMgr.Get()
	if migCfg.SchemaVersion != config.CurrentSchemaVersion || migCfg.Cloud.Enabled || migCfg.Cloud.OnlineConsent || migCfg.Cloud.Provider != "local_packs" {
		t.Fatalf("upgrade migration failed to force Cloud OFF: %+v", migCfg.Cloud)
	}
}

func TestAutoStartOptionalRevocableAndZeroResidual(t *testing.T) {
	h := newTestServer(t)

	// 1. Default OFF & Verified Clean
	rec := doReq(t, h, http.MethodGet, "/api/autostart/status", nil)
	if rec.Code != 200 {
		t.Fatalf("autostart status failed: %d", rec.Code)
	}
	var st platform.AutoStartStatus
	_ = json.Unmarshal(rec.Body.Bytes(), &st)
	if st.Enabled || !st.VerifiedClean {
		t.Fatalf("default auto-start must be OFF and VerifiedClean, got %+v", st)
	}

	// 2. Opt-in Enable
	rec = doReq(t, h, http.MethodPost, "/api/autostart", map[string]bool{"enable": true})
	if rec.Code != 200 {
		t.Fatalf("autostart enable failed: %d", rec.Code)
	}
	var resp struct {
		AutoStart platform.AutoStartStatus `json:"autostart"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if !resp.AutoStart.Enabled || resp.AutoStart.VerifiedClean {
		t.Fatalf("expected auto-start enabled after opt-in, got %+v", resp.AutoStart)
	}

	// 3. One-click Revoke & Clean All Residuals
	rec = doReq(t, h, http.MethodPost, "/api/autostart", map[string]bool{"enable": false})
	if rec.Code != 200 {
		t.Fatalf("autostart revoke failed: %d", rec.Code)
	}
	var resp2 struct {
		AutoStart platform.AutoStartStatus `json:"autostart"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &resp2)
	if resp2.AutoStart.Enabled || !resp2.AutoStart.VerifiedClean ||
		resp2.AutoStart.RegistryHKCURun || resp2.AutoStart.RegistryHKLMRun ||
		resp2.AutoStart.StartupFolderLnk || resp2.AutoStart.ScheduledTask || resp2.AutoStart.WindowsService {
		t.Fatalf("expected all 5 auto-start residuals cleanly removed, got %+v", resp2.AutoStart)
	}
}
