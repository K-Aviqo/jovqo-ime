package modules

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"jovqo-ime/internal/config"
	"jovqo-ime/internal/data"
	"jovqo-ime/internal/engine"
)

// CloudPackInfo describes a toggleable offline local domain lexicon pack.
type CloudPackInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Count       int    `json:"count"`
	Active      bool   `json:"active"`
}

// CloudLexicon manages offline domain packs plus strictly opt-in online cloud candidates.
// Guarantees:
// 1. Default OFF on fresh install, upgrade migration, and reset.
// 2. Requires explicit OnlineConsent + Cloud.Enabled + non-local provider before ANY outbound request.
// 3. Zero background preconnect, zero prefetch, zero silent retries.
// 4. Disabling immediately cancels all in-flight requests, closes idle connections, and clears cache.
type CloudLexicon struct {
	ds      *data.Dataset
	privacy *PrivacyGuard

	mu             sync.RWMutex
	cache          map[string][]engine.Candidate
	transport      *http.Transport
	client         *http.Client
	inflightCancel map[uint64]context.CancelFunc
	nextReqID      uint64
	outboundCalls  int64
}

// NewCloudLexicon creates a cloud lexicon service attached to PrivacyGuard with zero-keepalive-leak transport.
func NewCloudLexicon(ds *data.Dataset, privacy *PrivacyGuard) *CloudLexicon {
	tr := &http.Transport{
		DisableKeepAlives:     true, // Prevent persistent idle preconnections
		MaxIdleConns:          0,
		IdleConnTimeout:       1 * time.Second,
		ResponseHeaderTimeout: 600 * time.Millisecond,
	}
	return &CloudLexicon{
		ds:             ds,
		privacy:        privacy,
		cache:          make(map[string][]engine.Candidate, 256),
		transport:      tr,
		client:         &http.Client{Transport: tr},
		inflightCancel: make(map[uint64]context.CancelFunc),
	}
}

// OutboundCallCount returns the exact number of outbound HTTP requests actually attempted.
func (cl *CloudLexicon) OutboundCallCount() int64 {
	return atomic.LoadInt64(&cl.outboundCalls)
}

// StopAndDisconnect immediately cancels all in-flight cloud requests, closes idle sockets, and clears cached results.
func (cl *CloudLexicon) StopAndDisconnect(reason string) {
	cl.mu.Lock()
	for id, cancel := range cl.inflightCancel {
		cancel()
		delete(cl.inflightCancel, id)
	}
	cl.cache = make(map[string][]engine.Candidate, 64)
	cl.mu.Unlock()

	if cl.transport != nil {
		cl.transport.CloseIdleConnections()
	}
	if cl.privacy != nil && reason != "" {
		cl.privacy.RecordPolicy("cloud_lexicon", "internal://cloud-off", "CLOUD_DISABLED", reason)
	}
}

// ListPacks returns all embedded offline domain packs with their active status.
func (cl *CloudLexicon) ListPacks(cfg config.Config) []CloudPackInfo {
	activeSet := make(map[string]bool, len(cfg.Cloud.ActivePacks))
	for _, id := range cfg.Cloud.ActivePacks {
		activeSet[id] = true
	}
	var out []CloudPackInfo
	for id, p := range cl.ds.CloudPacks {
		out = append(out, CloudPackInfo{
			ID:          id,
			Name:        p.Name,
			Description: p.Description,
			Count:       len(p.Parsed),
			Active:      activeSet[id],
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// QueryOnline implements engine.CloudQuerier for strictly opt-in online cloud candidates.
// Never sends any request unless Cloud.Enabled && Cloud.OnlineConsent && Provider != local_packs && not blocked by PrivacyMode.
// Single-shot request only: zero preconnect, zero prefetch, zero silent retries.
func (cl *CloudLexicon) QueryOnline(pinyin string, cfg config.Config) []engine.Candidate {
	if !cfg.Cloud.Enabled || !cfg.Cloud.OnlineConsent || len(pinyin) < 2 {
		return nil
	}
	if cfg.Cloud.Provider == "local_packs" || cfg.Cloud.Provider == "" {
		return nil
	}

	// Check local memory cache first
	cl.mu.RLock()
	if cached, ok := cl.cache[pinyin]; ok {
		cl.mu.RUnlock()
		return cached
	}
	cl.mu.RUnlock()

	var endpoint string
	switch cfg.Cloud.Provider {
	case "custom_http":
		if cfg.Cloud.CustomURL == "" {
			return nil
		}
		endpoint = fmt.Sprintf("%s?q=%s", cfg.Cloud.CustomURL, url.QueryEscape(pinyin))
	case "google_ime_compat":
		endpoint = fmt.Sprintf("https://inputtools.google.com/request?text=%s&itc=zh-t-i0-pinyin&num=5&cp=0&cs=1&ie=utf-8&oe=utf-8", url.QueryEscape(pinyin))
	default:
		return nil
	}

	// Privacy Guard check (records every ALLOWED or BLOCKED_PRIVACY event in Audit Log)
	allowed, _ := cl.privacy.AllowOutbound(cfg, "cloud_lexicon", endpoint)
	if !allowed {
		return nil
	}

	timeout := time.Duration(cfg.Cloud.TimeoutMs) * time.Millisecond
	if timeout < 150*time.Millisecond {
		timeout = 450 * time.Millisecond
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	reqID := atomic.AddUint64(&cl.nextReqID, 1)

	cl.mu.Lock()
	cl.inflightCancel[reqID] = cancel
	cl.mu.Unlock()
	defer func() {
		cl.mu.Lock()
		delete(cl.inflightCancel, reqID)
		cl.mu.Unlock()
		cancel()
	}()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("User-Agent", "JOVQO-IME/1.1")
	atomic.AddInt64(&cl.outboundCalls, 1)

	// Single-shot request; zero retries on error or timeout
	resp, err := cl.client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 32*1024))
	if err != nil {
		return nil
	}

	var cands []engine.Candidate
	if cfg.Cloud.Provider == "google_ime_compat" {
		var parsed []interface{}
		if err := json.Unmarshal(body, &parsed); err == nil && len(parsed) >= 2 {
			if status, _ := parsed[0].(string); status == "SUCCESS" {
				if arr, ok := parsed[1].([]interface{}); ok && len(arr) > 0 {
					if first, ok := arr[0].([]interface{}); ok && len(first) >= 2 {
						if words, ok := first[1].([]interface{}); ok {
							for i, w := range words {
								if s, ok := w.(string); ok && s != "" {
									cands = append(cands, engine.Candidate{
										Text:   s,
										Hint:   "在线云词",
										Source: "cloud",
										Badge:  "云词",
										Score:  710000 - i*1500,
										Code:   pinyin,
									})
								}
							}
						}
					}
				}
			}
		}
	} else {
		var payload struct {
			Candidates []string `json:"candidates"`
		}
		if err := json.Unmarshal(body, &payload); err == nil {
			for i, s := range payload.Candidates {
				if s != "" {
					cands = append(cands, engine.Candidate{
						Text:   s,
						Hint:   "自定义云词",
						Source: "cloud",
						Badge:  "云词",
						Score:  710000 - i*1500,
						Code:   pinyin,
					})
				}
			}
		}
	}

	if len(cands) > 0 {
		cl.mu.Lock()
		if len(cl.cache) > 512 {
			cl.cache = make(map[string][]engine.Candidate, 256)
		}
		cl.cache[pinyin] = cands
		cl.mu.Unlock()
	}
	return cands
}
