package server

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strings"
	"sync"
	"unicode/utf8"

	"jovqo-ime/internal/config"
	"jovqo-ime/internal/engine"
	"jovqo-ime/internal/modules"
	"jovqo-ime/internal/ota"
	"jovqo-ime/internal/platform"
	"jovqo-ime/web"
)

// App bundles all JOVQO IME subsystems for HTTP API exposure.
type App struct {
	CfgMgr      *config.Manager
	Engine      *engine.Engine
	DictMgr     *modules.DictManager
	Handwriting *modules.HandwritingRecognizer
	Clipboard   *modules.ClipboardManager
	Cloud       *modules.CloudLexicon
	Sync        *modules.SyncManager
	Emoji       *modules.EmojiCatalog
	Voice       *modules.VoiceProcessor
	Privacy     *modules.PrivacyGuard
	Bridge      platform.Bridge

	// OTA update wiring (all optional; zero values use production
	// defaults). OTAClient/InstallDir/LaunchUpdater exist so tests can
	// point at a local dummy release server and a dummy install dir.
	OTAClient     *ota.Client
	InstallDir    string
	LaunchUpdater func(scriptPath string) error
	OnQuit        func() // called after the updater script starts, so it can replace files
	otaMu         sync.Mutex
	otaTracker    *ota.Tracker
	otaTrackerMu  sync.Mutex
	dictMu        sync.Mutex
}

func (a *App) dictManager() *modules.DictManager {
	a.dictMu.Lock()
	defer a.dictMu.Unlock()
	if a.DictMgr == nil {
		a.DictMgr = modules.NewDictManager(a.Engine, a.CfgMgr.DataDir())
	}
	return a.DictMgr
}

// otaProgress returns the shared OTA progress tracker, creating it on
// first use so zero-value App literals in tests keep working.
func (a *App) otaProgress() *ota.Tracker {
	a.otaTrackerMu.Lock()
	defer a.otaTrackerMu.Unlock()
	if a.otaTracker == nil {
		a.otaTracker = ota.NewTracker()
	}
	return a.otaTracker
}

// Handler builds the complete local loopback HTTP mux (API + embedded UI).
func (a *App) Handler() http.Handler {
	mux := http.NewServeMux()

	// API routes
	mux.HandleFunc("/api/bootstrap", a.handleBootstrap)
	mux.HandleFunc("/api/config", a.handleConfig)
	mux.HandleFunc("/api/config/reset", a.handleConfigReset)
	mux.HandleFunc("/api/autostart/status", a.handleAutoStartStatus)
	mux.HandleFunc("/api/autostart", a.handleAutoStart)
	mux.HandleFunc("/api/ime/query", a.handleQuery)
	mux.HandleFunc("/api/ime/commit", a.handleCommit)
	mux.HandleFunc("/api/ime/punctuation", a.handlePunctuation)
	mux.HandleFunc("/api/ime/inject", a.handleInject)
	mux.HandleFunc("/api/handwriting/recognize", a.handleHandwriting)
	mux.HandleFunc("/api/emoji/categories", a.handleEmojiCategories)
	mux.HandleFunc("/api/emoji/search", a.handleEmojiSearch)
	mux.HandleFunc("/api/emoji/fallback", a.handleEmojiFallback)
	mux.HandleFunc("/api/emoji/use", a.handleEmojiUse)
	mux.HandleFunc("/api/clipboard", a.handleClipboardList)
	mux.HandleFunc("/api/clipboard/record", a.handleClipboardRecord)
	mux.HandleFunc("/api/clipboard/pin", a.handleClipboardPin)
	mux.HandleFunc("/api/clipboard/delete", a.handleClipboardDelete)
	mux.HandleFunc("/api/clipboard/clear", a.handleClipboardClear)
	mux.HandleFunc("/api/clipboard/paste", a.handleClipboardPaste)
	mux.HandleFunc("/api/voice/postprocess", a.handleVoicePostProcess)
	mux.HandleFunc("/api/voice/whisper", a.handleVoiceWhisper)
	mux.HandleFunc("/api/voice/win_dictation", a.handleWinDictation)
	mux.HandleFunc("/api/dict/import_text", a.handleDictImportText)
	mux.HandleFunc("/api/dict/clear_history", a.handleDictClearHistory)
	mux.HandleFunc("/api/dict/snapshots", a.handleDictSnapshots)
	mux.HandleFunc("/api/dict/rollback", a.handleDictRollback)
	mux.HandleFunc("/api/sync/export", a.handleSyncExport)
	mux.HandleFunc("/api/sync/import", a.handleSyncImport)
	mux.HandleFunc("/api/sync/folder", a.handleSyncFolder)
	mux.HandleFunc("/api/sync/webdav", a.handleSyncWebDAV)
	mux.HandleFunc("/api/privacy/report", a.handlePrivacyReport)
	mux.HandleFunc("/api/privacy/toggle", a.handlePrivacyToggle)
	mux.HandleFunc("/api/live/state", a.handleLiveState)
	mux.HandleFunc("/api/ota/check", a.handleOTACheck)
	mux.HandleFunc("/api/ota/apply", a.handleOTAApply)
	mux.HandleFunc("/api/ota/progress", a.handleOTAProgress)
	mux.HandleFunc("/api/ota/cancel", a.handleOTACancel)

	// Embedded static UI
	subFS, err := fs.Sub(web.Assets, ".")
	if err == nil {
		fileServer := http.FileServer(http.FS(subFS))
		mux.Handle("/", fileServer)
	}

	return withSecurityHeaders(mux)
}

func withSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Strictly local-only app headers
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-JOVQO-Zero-Telemetry", "true")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]interface{}{"error": msg})
}

func decodeJSON(r *http.Request, dst interface{}) error {
	defer r.Body.Close()
	return json.NewDecoder(io.LimitReader(r.Body, 4*1024*1024)).Decode(dst)
}

func (a *App) handleBootstrap(w http.ResponseWriter, r *http.Request) {
	cfg := a.CfgMgr.Get()
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"brand":                config.BrandName,
		"app_name":             config.AppName,
		"author":               config.AuthorName,
		"version":              config.Version,
		"config":               cfg,
		"stats":                a.Engine.Stats(),
		"shuangpin_schemes":    engine.GetShuangpinTables(),
		"cloud_packs":          a.Cloud.ListPacks(cfg),
		"cloud_outbound_calls": a.Cloud.OutboundCallCount(),
		"emoji_categories":     a.Emoji.Categories(),
		"privacy_report":       a.Privacy.Report(cfg),
		"autostart":            a.Bridge.VerifyAutoStart(),
		"platform":             a.Bridge.PlatformInfo(),
		"live_state":           a.Bridge.LiveState(),
	})
}

func (a *App) handleConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		writeJSON(w, http.StatusOK, a.CfgMgr.Get())
		return
	}
	if r.Method != http.MethodPost && r.Method != http.MethodPut {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	prev := a.CfgMgr.Get()
	var next config.Config
	if err := decodeJSON(r, &next); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	if err := a.CfgMgr.Update(next); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	updated := a.CfgMgr.Get()

	// Immediately terminate any active cloud connections when cloud is disabled or consent revoked
	if (prev.Cloud.Enabled && !updated.Cloud.Enabled) ||
		(prev.Cloud.OnlineConsent && !updated.Cloud.OnlineConsent) ||
		(prev.Cloud.Provider != "local_packs" && updated.Cloud.Provider == "local_packs") {
		a.Cloud.StopAndDisconnect("云候选已关闭：立即停止所有外联并释放连接，零后台重试")
	}

	if prev.AutoStartWindows != updated.AutoStartWindows {
		_ = a.Bridge.SetAutoStart(updated.AutoStartWindows)
		updated = a.CfgMgr.Get()
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"config":               updated,
		"cloud_packs":          a.Cloud.ListPacks(updated),
		"cloud_outbound_calls": a.Cloud.OutboundCallCount(),
		"autostart":            a.Bridge.VerifyAutoStart(),
		"privacy_report":       a.Privacy.Report(updated),
	})
}

func (a *App) handleConfigReset(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	if err := a.CfgMgr.ResetToDefaults(true); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	a.Cloud.StopAndDisconnect("已恢复默认设置：云候选重置为关闭，零外联")
	_ = a.Bridge.SetAutoStart(false)
	updated := a.CfgMgr.Get()
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"config":               updated,
		"cloud_packs":          a.Cloud.ListPacks(updated),
		"cloud_outbound_calls": a.Cloud.OutboundCallCount(),
		"autostart":            a.Bridge.VerifyAutoStart(),
		"privacy_report":       a.Privacy.Report(updated),
	})
}

func (a *App) handleAutoStartStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, a.Bridge.VerifyAutoStart())
}

func (a *App) handleAutoStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req struct {
		Enable bool `json:"enable"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := a.Bridge.SetAutoStart(req.Enable); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"config":    a.CfgMgr.Get(),
		"autostart": a.Bridge.VerifyAutoStart(),
	})
}

func (a *App) handleQuery(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req struct {
		Raw string `json:"raw"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	cfg := a.CfgMgr.Get()
	res := a.Engine.Query(req.Raw, cfg)
	writeJSON(w, http.StatusOK, res)
}

func (a *App) handleCommit(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req struct {
		PrevText string `json:"prev_text"`
		Word     string `json:"word"`
		Code     string `json:"code"`
		Inject   bool   `json:"inject"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	cfg := a.CfgMgr.Get()
	learned := a.Engine.Learn(req.PrevText, req.Word, req.Code, cfg)
	assoc := a.Engine.PredictNext(req.Word, cfg)
	if req.Inject && req.Word != "" {
		_ = a.Bridge.InjectText(req.Word)
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"committed":    req.Word,
		"learned":      learned,
		"associations": assoc,
		"stats":        a.Engine.Stats(),
	})
}

func (a *App) handlePunctuation(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req struct {
		Char     string `json:"char"`
		PrevChar string `json:"prev_char"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(req.Char) == 0 {
		writeJSON(w, http.StatusOK, map[string]string{"output": ""})
		return
	}
	var prevR rune
	if req.PrevChar != "" {
		prevR, _ = utf8.DecodeLastRuneInString(req.PrevChar)
	}
	out := a.Engine.FormatPunctuation(req.Char[0], prevR, a.CfgMgr.Get())
	writeJSON(w, http.StatusOK, map[string]string{"output": out})
}

func (a *App) handleInject(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req struct {
		Text string `json:"text"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := a.Bridge.InjectText(req.Text); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "text": req.Text})
}

func (a *App) handleHandwriting(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req struct {
		Strokes []modules.Stroke `json:"strokes"`
		Limit   int              `json:"limit"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	res := a.Handwriting.Recognize(req.Strokes, req.Limit)
	writeJSON(w, http.StatusOK, res)
}

func (a *App) handleEmojiCategories(w http.ResponseWriter, r *http.Request) {
	mode := r.URL.Query().Get("mode")
	if mode == "" {
		mode = a.CfgMgr.Get().EmojiFallbackMode
	}
	writeJSON(w, http.StatusOK, a.Emoji.CategoriesForMode(mode))
}

func (a *App) handleEmojiSearch(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	mode := r.URL.Query().Get("mode")
	if mode == "" {
		mode = a.CfgMgr.Get().EmojiFallbackMode
	}
	res := a.Emoji.SearchWithFallback(q, mode)
	writeJSON(w, http.StatusOK, res)
}

func (a *App) handleEmojiFallback(w http.ResponseWriter, r *http.Request) {
	em := r.URL.Query().Get("emoji")
	mode := r.URL.Query().Get("mode")
	if mode == "" {
		mode = a.CfgMgr.Get().EmojiFallbackMode
	}
	writeJSON(w, http.StatusOK, a.Emoji.Resolve(em, mode))
}

func (a *App) handleEmojiUse(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req struct {
		Emoji  string `json:"emoji"`
		Inject bool   `json:"inject"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	a.Emoji.RecordUse(req.Emoji)
	if req.Inject && req.Emoji != "" {
		_ = a.Bridge.InjectText(req.Emoji)
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":         true,
		"categories": a.Emoji.Categories(),
	})
}

func (a *App) handleClipboardList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	cfg := a.CfgMgr.Get()
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"items":  a.Clipboard.List(q),
		"paused": cfg.Privacy.PrivacyMode && cfg.Privacy.PauseClipInPriv,
	})
}

func (a *App) handleClipboardRecord(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req struct {
		Text   string `json:"text"`
		Source string `json:"source"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Source == "" {
		req.Source = "手动添加"
	}
	recorded := a.Clipboard.Record(req.Text, req.Source, a.CfgMgr.Get())
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"recorded": recorded,
		"items":    a.Clipboard.List(""),
	})
}

func (a *App) handleClipboardPin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	a.Clipboard.TogglePin(req.ID)
	writeJSON(w, http.StatusOK, map[string]interface{}{"items": a.Clipboard.List("")})
}

func (a *App) handleClipboardDelete(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	a.Clipboard.Delete(req.ID)
	writeJSON(w, http.StatusOK, map[string]interface{}{"items": a.Clipboard.List("")})
}

func (a *App) handleClipboardClear(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IncludePinned bool `json:"include_pinned"`
	}
	_ = decodeJSON(r, &req)
	a.Clipboard.Clear(req.IncludePinned)
	writeJSON(w, http.StatusOK, map[string]interface{}{"items": a.Clipboard.List("")})
}

func (a *App) handleClipboardPaste(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Text   string `json:"text"`
		Inject bool   `json:"inject"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	_ = a.Bridge.CopyToClipboard(req.Text)
	if req.Inject {
		_ = a.Bridge.InjectText(req.Text)
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true})
}

func (a *App) handleVoicePostProcess(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Text   string `json:"text"`
		Inject bool   `json:"inject"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	cleaned := a.Voice.PostProcessText(req.Text, a.CfgMgr.Get())
	if req.Inject && cleaned != "" {
		_ = a.Bridge.InjectText(cleaned)
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"text": cleaned})
}

func (a *App) handleVoiceWhisper(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	file, hdr, err := r.FormFile("audio")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "missing audio file")
		return
	}
	defer file.Close()
	dataBytes, err := io.ReadAll(io.LimitReader(file, 16<<20))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	txt, err := a.Voice.TranscribeWhisper(dataBytes, hdr.Filename, a.CfgMgr.Get())
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"text": txt})
}

func (a *App) handleWinDictation(w http.ResponseWriter, r *http.Request) {
	if err := a.Bridge.TriggerDictation(); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true})
}

func (a *App) handleDictImportText(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Text string `json:"text"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	count := a.Engine.ImportCustomText(req.Text)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"imported": count,
		"stats":    a.Engine.Stats(),
	})
}

func (a *App) handleDictClearHistory(w http.ResponseWriter, r *http.Request) {
	if err := a.Engine.ClearUserHistory(); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":    true,
		"stats": a.Engine.Stats(),
	})
}

func (a *App) handleDictSnapshots(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "GET required")
		return
	}
	activeID, snaps := a.dictManager().ListSnapshots()
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"active_id": activeID,
		"snapshots": snaps,
		"stats":     a.Engine.Stats(),
	})
}

func (a *App) handleDictRollback(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req struct {
		SnapshotID string `json:"snapshot_id"`
		ToBuiltin  bool   `json:"to_builtin"`
	}
	_ = decodeJSON(r, &req)
	dm := a.dictManager()
	if req.ToBuiltin {
		if err := dm.RollbackToBuiltin(); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		activeID, snaps := dm.ListSnapshots()
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"ok":        true,
			"active_id": activeID,
			"snapshots": snaps,
			"stats":     a.Engine.Stats(),
		})
		return
	}
	snap, err := dm.Rollback(req.SnapshotID)
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	activeID, snaps := dm.ListSnapshots()
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":        true,
		"restored":  snap,
		"active_id": activeID,
		"snapshots": snaps,
		"stats":     a.Engine.Stats(),
	})
}

func (a *App) handleSyncExport(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Passphrase string `json:"passphrase"`
	}
	_ = decodeJSON(r, &req)
	raw, encrypted, err := a.Sync.ExportBundle(req.Passphrase)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"filename":   "jovqo-backup.jovqo",
		"encrypted":  encrypted,
		"data_b64":   base64.StdEncoding.EncodeToString(raw),
		"byte_count": len(raw),
	})
}

func (a *App) handleSyncImport(w http.ResponseWriter, r *http.Request) {
	var req struct {
		DataB64    string `json:"data_b64"`
		Passphrase string `json:"passphrase"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	raw, err := base64.StdEncoding.DecodeString(req.DataB64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无效的备份数据编码")
		return
	}
	res, err := a.Sync.ImportBundle(raw, req.Passphrase)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"result": res,
		"config": a.CfgMgr.Get(),
		"stats":  a.Engine.Stats(),
	})
}

func (a *App) handleSyncFolder(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Folder     string `json:"folder"`
		Passphrase string `json:"passphrase"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	res, err := a.Sync.SyncLocalFolder(req.Folder, req.Passphrase)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"result": res,
		"config": a.CfgMgr.Get(),
		"stats":  a.Engine.Stats(),
	})
}

func (a *App) handleSyncWebDAV(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Passphrase string `json:"passphrase"`
	}
	_ = decodeJSON(r, &req)
	res, err := a.Sync.SyncWebDAV(req.Passphrase)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"result":         res,
		"config":         a.CfgMgr.Get(),
		"stats":          a.Engine.Stats(),
		"privacy_report": a.Privacy.Report(a.CfgMgr.Get()),
	})
}

func (a *App) handlePrivacyReport(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, a.Privacy.Report(a.CfgMgr.Get()))
}

func (a *App) handlePrivacyToggle(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PrivacyMode *bool `json:"privacy_mode"`
	}
	_ = decodeJSON(r, &req)
	_ = a.CfgMgr.Mutate(func(c *config.Config) {
		if req.PrivacyMode != nil {
			c.Privacy.PrivacyMode = *req.PrivacyMode
		} else {
			c.Privacy.PrivacyMode = !c.Privacy.PrivacyMode
		}
	})
	cfg := a.CfgMgr.Get()
	if cfg.Privacy.PrivacyMode && cfg.Privacy.BlockNetworkInPriv {
		a.Cloud.StopAndDisconnect("隐私模式已开启：立即中止所有云候选外联连接")
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"config":         cfg,
		"privacy_report": a.Privacy.Report(cfg),
	})
}

func (a *App) handleLiveState(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, a.Bridge.LiveState())
}

// ListenAddress formats loopback-only address (never exposes to LAN for zero-attack-surface privacy).
func ListenAddress(port int) string {
	return fmt.Sprintf("127.0.0.1:%d", port)
}
