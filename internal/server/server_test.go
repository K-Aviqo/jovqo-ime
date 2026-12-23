package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"jovqo-ime/internal/config"
	"jovqo-ime/internal/data"
	"jovqo-ime/internal/engine"
	"jovqo-ime/internal/modules"
	"jovqo-ime/internal/platform"
)

func newTestServer(t *testing.T) http.Handler {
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

	app := &App{
		CfgMgr:      cfgMgr,
		Engine:      eng,
		Handwriting: modules.NewHandwritingRecognizer(ds.StrokeEntries),
		Clipboard:   modules.NewClipboardManager(dir),
		Cloud:       cloud,
		Sync:        modules.NewSyncManager(cfgMgr, eng, priv),
		Emoji:       modules.NewEmojiCatalog(ds),
		Voice:       modules.NewVoiceProcessor(priv),
		Privacy:     priv,
		Bridge:      platform.NewBridge(platform.Deps{CfgMgr: cfgMgr, Engine: eng, Clipboard: modules.NewClipboardManager(dir), Privacy: priv}),
	}
	return app.Handler()
}

func doReq(t *testing.T, h http.Handler, method, path string, body interface{}) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestEndToEndHTTPAPI(t *testing.T) {
	h := newTestServer(t)

	// 1. Static UI served cleanly with Zero-Telemetry header
	rec := doReq(t, h, http.MethodGet, "/", nil)
	if rec.Code != 200 || rec.Header().Get("X-JOVQO-Zero-Telemetry") != "true" {
		t.Fatalf("index page failed: code=%d hdr=%q", rec.Code, rec.Header().Get("X-JOVQO-Zero-Telemetry"))
	}

	// 2. Bootstrap returns brand JOVQO and author JOVQO
	rec = doReq(t, h, http.MethodGet, "/api/bootstrap", nil)
	if rec.Code != 200 {
		t.Fatalf("bootstrap failed: %d %s", rec.Code, rec.Body.String())
	}
	var boot map[string]interface{}
	_ = json.Unmarshal(rec.Body.Bytes(), &boot)
	if boot["brand"] != "JOVQO" || boot["author"] != "JOVQO" {
		t.Fatalf("unexpected brand/author: %+v", boot)
	}

	// 3. Query & Commit + Smart Association
	rec = doReq(t, h, http.MethodPost, "/api/ime/query", map[string]string{"raw": "zhongguo"})
	if rec.Code != 200 {
		t.Fatalf("query failed: %d", rec.Code)
	}
	var qr engine.QueryResult
	_ = json.Unmarshal(rec.Body.Bytes(), &qr)
	if len(qr.Candidates) == 0 || qr.Candidates[0].Text != "中国" {
		t.Fatalf("expected 中国 first, got %+v", qr.Candidates)
	}

	rec = doReq(t, h, http.MethodPost, "/api/ime/commit", map[string]interface{}{
		"word": "中国", "code": "zhong guo",
	})
	if rec.Code != 200 {
		t.Fatalf("commit failed: %d", rec.Code)
	}
	var cr struct {
		Learned      bool               `json:"learned"`
		Associations []engine.Candidate `json:"associations"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &cr)
	if !cr.Learned || len(cr.Associations) == 0 {
		t.Fatalf("expected learned=true and associations, got %+v", cr)
	}

	// 4. Handwriting API
	rec = doReq(t, h, http.MethodPost, "/api/handwriting/recognize", map[string]interface{}{
		"strokes": [][][2]float64{},
		"limit":   8,
	})
	if rec.Code != 200 {
		t.Fatalf("handwriting empty failed: %d", rec.Code)
	}
	rec = doReq(t, h, http.MethodPost, "/api/handwriting/recognize", map[string]interface{}{
		"strokes": [][]map[string]float64{
			{{"x": 20, "y": 100}, {"x": 220, "y": 100}},
		},
		"limit": 8,
	})
	var hwr modules.HandwritingResult
	_ = json.Unmarshal(rec.Body.Bytes(), &hwr)
	if len(hwr.Candidates) == 0 || hwr.Candidates[0].Char != "一" {
		t.Fatalf("handwriting expected 一, got %+v", hwr)
	}

	// 5. Privacy Toggle + Sync Export/Import roundtrip
	rec = doReq(t, h, http.MethodPost, "/api/sync/export", map[string]string{"passphrase": "k-zong-pass"})
	if rec.Code != 200 {
		t.Fatalf("export failed: %d", rec.Code)
	}
	var exp map[string]interface{}
	_ = json.Unmarshal(rec.Body.Bytes(), &exp)
	if exp["encrypted"] != true {
		t.Fatalf("expected encrypted=true, got %+v", exp)
	}
	rec = doReq(t, h, http.MethodPost, "/api/sync/import", map[string]string{
		"data_b64":   exp["data_b64"].(string),
		"passphrase": "k-zong-pass",
	})
	if rec.Code != 200 {
		t.Fatalf("import failed: %d %s", rec.Code, rec.Body.String())
	}

	// 6. Privacy mode toggle blocks learning and reports 0 telemetry
	rec = doReq(t, h, http.MethodPost, "/api/privacy/toggle", map[string]bool{"privacy_mode": true})
	if rec.Code != 200 {
		t.Fatalf("privacy toggle failed: %d", rec.Code)
	}
	rec = doReq(t, h, http.MethodPost, "/api/ime/commit", map[string]interface{}{
		"word": "保密内容", "code": "bao mi nei rong",
	})
	var cr2 struct{ Learned bool `json:"learned"` }
	_ = json.Unmarshal(rec.Body.Bytes(), &cr2)
	if cr2.Learned {
		t.Fatalf("expected learned=false while privacy_mode=true")
	}

	// 7. Voice postprocess & Emoji search
	rec = doReq(t, h, http.MethodPost, "/api/voice/postprocess", map[string]interface{}{
		"text": "测试语音逗号真流畅句号",
	})
	if !bytes.Contains(rec.Body.Bytes(), []byte("测试语音，真流畅。")) {
		t.Fatalf("voice postprocess failed: %s", rec.Body.String())
	}
	rec = doReq(t, h, http.MethodGet, "/api/emoji/search?q=开心", nil)
	if rec.Code != 200 || !bytes.Contains(rec.Body.Bytes(), []byte("😄")) {
		t.Fatalf("emoji search failed: %s", rec.Body.String())
	}
}
