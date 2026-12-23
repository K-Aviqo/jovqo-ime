package platform

import (
	"encoding/json"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"jovqo-ime/internal/config"
	"jovqo-ime/internal/engine"
)

// IPCRequest is the JSON-line message sent from JOVQO-TSF-*.dll over \\.\pipe\JOVQO_IME_IPC.
type IPCRequest struct {
	Op       string `json:"op"` // status | query | commit | punctuation | toggle_lang | toggle_privacy | open_panel | poll_pending
	Raw      string `json:"raw,omitempty"`
	PrevText string `json:"prev_text,omitempty"`
	Word     string `json:"word,omitempty"`
	Code     string `json:"code,omitempty"`
	Char     string `json:"char,omitempty"`
	PrevChar string `json:"prev_char,omitempty"`
	Tab      string `json:"tab,omitempty"`
}

// IPCCandidate is a compact candidate payload returned to the TSF DLL.
type IPCCandidate struct {
	Text       string `json:"text"`
	Hint       string `json:"hint,omitempty"`
	Badge      string `json:"badge,omitempty"`
	Code       string `json:"code,omitempty"`
	ConsumeLen int    `json:"consume_len,omitempty"`
}

// IPCResponse is the JSON-line response sent back to the TSF DLL.
type IPCResponse struct {
	OK                 bool           `json:"ok"`
	Enabled            bool           `json:"enabled"`
	ChineseMode        bool           `json:"chinese_mode"`
	FullWidthPunc      bool           `json:"full_width_punc"`
	PrivacyMode        bool           `json:"privacy_mode"`
	ShuangpinSemicolon bool           `json:"shuangpin_semicolon"`
	ModeLabel          string         `json:"mode_label,omitempty"`
	DisplayCode        string         `json:"display_code,omitempty"`
	Layout             string         `json:"layout,omitempty"`
	CandidateCount     int            `json:"candidate_count,omitempty"`
	FontSize           int            `json:"font_size,omitempty"`
	BorderRadius       int            `json:"border_radius,omitempty"`
	GlassOpacity       float64        `json:"glass_opacity,omitempty"`
	Preset             string         `json:"preset,omitempty"`
	Candidates         []IPCCandidate `json:"candidates,omitempty"`
	Output             string         `json:"output,omitempty"`
	Text               string         `json:"text,omitempty"`
}

// IPCHandler serves JSON-line RPC requests from in-process TSF COM DLL instances.
type IPCHandler struct {
	mu            sync.Mutex
	deps          Deps
	onOpenPanel   func(tab string)
	onTrayRefresh func()
	pendingQueue  []string
	lastCommitted string
	lastActivity  time.Time
	totalRequests int64
}

// NewIPCHandler creates a cross-platform TSF IPC protocol handler.
func NewIPCHandler(deps Deps, onOpenPanel func(tab string), onTrayRefresh func()) *IPCHandler {
	return &IPCHandler{
		deps:          deps,
		onOpenPanel:   onOpenPanel,
		onTrayRefresh: onTrayRefresh,
	}
}

// EnqueueCommit queues Unicode text (from Handwriting, Voice, Emoji, Clipboard)
// to be inserted cleanly by the active Windows TSF Text Service via ITfInsertAtSelection.
func (h *IPCHandler) EnqueueCommit(text string) {
	if text == "" {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.pendingQueue) >= 32 {
		h.pendingQueue = h.pendingQueue[1:]
	}
	h.pendingQueue = append(h.pendingQueue, text)
	h.lastCommitted = text
}

// PopPendingCommit returns and removes the oldest pending commit text, or empty string.
func (h *IPCHandler) PopPendingCommit() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.pendingQueue) == 0 {
		return ""
	}
	txt := h.pendingQueue[0]
	h.pendingQueue = h.pendingQueue[1:]
	return txt
}

// Metrics returns live TSF IPC activity stats.
func (h *IPCHandler) Metrics() (totalReqs int64, activeRecently bool, lastCommitted string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.totalRequests, !h.lastActivity.IsZero() && time.Since(h.lastActivity) < 10*time.Second, h.lastCommitted
}

// HandleLine processes a single UTF-8 JSON line from a TSF DLL client and returns a JSON line response.
func (h *IPCHandler) HandleLine(line string) string {
	var req IPCRequest
	if err := json.Unmarshal([]byte(strings.TrimSpace(line)), &req); err != nil {
		b, _ := json.Marshal(IPCResponse{OK: false})
		return string(b)
	}

	h.mu.Lock()
	h.lastActivity = time.Now()
	h.totalRequests++
	h.mu.Unlock()

	cfg := h.deps.CfgMgr.Get()
	resp := IPCResponse{
		OK:                 true,
		Enabled:            cfg.Enabled,
		ChineseMode:        cfg.ChineseMode,
		FullWidthPunc:      cfg.FullWidthPunc,
		PrivacyMode:        cfg.Privacy.PrivacyMode,
		ShuangpinSemicolon: cfg.InputMode == config.ModeShuangpin && (cfg.ShuangpinScheme == config.SPMicrosoft || cfg.ShuangpinScheme == config.SPSogou),
		ModeLabel:          inputModeLabel(cfg.InputMode),
	}

	switch req.Op {
	case "status":
		// Already populated above

	case "query":
		qr := h.deps.Engine.Query(req.Raw, cfg)
		resp.DisplayCode = qr.DisplayCode
		resp.Layout = cfg.Theme.CandidateLayout
		resp.CandidateCount = cfg.Theme.CandidateCount
		resp.FontSize = cfg.Theme.FontSize
		resp.BorderRadius = cfg.Theme.BorderRadius
		resp.GlassOpacity = cfg.Theme.GlassOpacity
		resp.Preset = cfg.Theme.Preset
		resp.Candidates = make([]IPCCandidate, 0, len(qr.Candidates))
		for _, c := range qr.Candidates {
			resp.Candidates = append(resp.Candidates, IPCCandidate{
				Text:       c.Text,
				Hint:       c.Hint,
				Badge:      c.Badge,
				Code:       c.Code,
				ConsumeLen: c.ConsumeLen,
			})
		}

	case "commit":
		if req.Word != "" {
			h.deps.Engine.Learn(req.PrevText, req.Word, req.Code, cfg)
			h.mu.Lock()
			h.lastCommitted = req.Word
			h.mu.Unlock()
		}

	case "punctuation":
		if len(req.Char) > 0 {
			var prevR rune
			if req.PrevChar != "" {
				prevR, _ = utf8.DecodeLastRuneInString(req.PrevChar)
			}
			resp.Output = h.deps.Engine.FormatPunctuation(req.Char[0], prevR, cfg)
		}

	case "toggle_lang":
		_ = h.deps.CfgMgr.Mutate(func(c *config.Config) {
			c.ChineseMode = !c.ChineseMode
		})
		nc := h.deps.CfgMgr.Get()
		resp.ChineseMode = nc.ChineseMode
		resp.PrivacyMode = nc.Privacy.PrivacyMode
		resp.ModeLabel = inputModeLabel(nc.InputMode)
		if h.onTrayRefresh != nil {
			h.onTrayRefresh()
		}

	case "toggle_privacy":
		_ = h.deps.CfgMgr.Mutate(func(c *config.Config) {
			c.Privacy.PrivacyMode = !c.Privacy.PrivacyMode
		})
		nc := h.deps.CfgMgr.Get()
		resp.ChineseMode = nc.ChineseMode
		resp.PrivacyMode = nc.Privacy.PrivacyMode
		if h.onTrayRefresh != nil {
			h.onTrayRefresh()
		}

	case "open_panel":
		if h.onOpenPanel != nil {
			go h.onOpenPanel(req.Tab)
		}

	case "poll_pending":
		resp.Text = h.PopPendingCommit()
	}

	b, _ := json.Marshal(resp)
	return string(b)
}

func inputModeLabel(m config.InputMode) string {
	switch m {
	case config.ModeShuangpin:
		return "双拼"
	case config.ModeWubi86:
		return "五笔86"
	case config.ModeWubi98:
		return "五笔98"
	case config.ModeWubiPinyin:
		return "五拼"
	default:
		return "拼音"
	}
}

// Keep engine import referenced cleanly
var _ engine.Candidate
