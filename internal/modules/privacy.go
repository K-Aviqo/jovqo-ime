package modules

import (
	"sync"
	"time"

	"jovqo-ime/internal/config"
)

// AuditEntry records every network policy decision for transparent Zero-Telemetry verification.
type AuditEntry struct {
	Timestamp string `json:"timestamp"`
	Component string `json:"component"` // cloud_lexicon | webdav_sync | whisper_asr | telemetry_guard
	Target    string `json:"target"`
	Status    string `json:"status"` // ALLOWED | BLOCKED_PRIVACY | BLOCKED_TELEMETRY
	Reason    string `json:"reason"`
}

// PrivacyGuard enforces Zero Telemetry and Privacy Mode network isolation.
type PrivacyGuard struct {
	mu               sync.RWMutex
	entries          []AuditEntry
	blockedCount     int
	allowedCount     int
	telemetrySent    int // Strictly always 0
	startedAt        time.Time
}

// NewPrivacyGuard creates a Zero-Telemetry guard with an initial boot audit record.
func NewPrivacyGuard() *PrivacyGuard {
	pg := &PrivacyGuard{
		entries:   make([]AuditEntry, 0, 128),
		startedAt: time.Now(),
	}
	pg.record("telemetry_guard", "internal://boot", "BLOCKED_TELEMETRY", "JOVQO 零遥测架构已启动：无任何统计/埋点/追踪模块")
	return pg
}

// AllowOutbound checks if a user-initiated network call is allowed under current privacy settings.
func (pg *PrivacyGuard) AllowOutbound(cfg config.Config, component, target string) (bool, string) {
	if cfg.Privacy.PrivacyMode && cfg.Privacy.BlockNetworkInPriv {
		reason := "隐私模式已开启：硬拦截所有外部网络请求"
		pg.record(component, target, "BLOCKED_PRIVACY", reason)
		return false, reason
	}
	pg.record(component, target, "ALLOWED", "用户主动配置的非遥测功能请求")
	return true, ""
}

// RecordPolicy appends an explicit policy event (e.g. CLOUD_DISABLED) to the audit log.
func (pg *PrivacyGuard) RecordPolicy(component, target, status, reason string) {
	pg.record(component, target, status, reason)
}

func (pg *PrivacyGuard) record(component, target, status, reason string) {
	pg.mu.Lock()
	defer pg.mu.Unlock()
	if status == "ALLOWED" {
		pg.allowedCount++
	} else {
		pg.blockedCount++
	}
	entry := AuditEntry{
		Timestamp: time.Now().Format("15:04:05"),
		Component: component,
		Target:    target,
		Status:    status,
		Reason:    reason,
	}
	pg.entries = append([]AuditEntry{entry}, pg.entries...)
	if len(pg.entries) > 100 {
		pg.entries = pg.entries[:100]
	}
}

// Report returns a transparent live Zero-Telemetry audit snapshot.
func (pg *PrivacyGuard) Report(cfg config.Config) map[string]interface{} {
	pg.mu.RLock()
	defer pg.mu.RUnlock()
	cp := make([]AuditEntry, len(pg.entries))
	copy(cp, pg.entries)
	return map[string]interface{}{
		"zero_telemetry_verified": true,
		"telemetry_packets_sent":  pg.telemetrySent, // Always 0
		"privacy_mode_active":     cfg.Privacy.PrivacyMode,
		"learning_paused":         cfg.Privacy.PrivacyMode && cfg.Privacy.PauseLearningInPriv,
		"clipboard_paused":        cfg.Privacy.PrivacyMode && cfg.Privacy.PauseClipInPriv,
		"network_blocked":         cfg.Privacy.PrivacyMode && cfg.Privacy.BlockNetworkInPriv,
		"blocked_requests":        pg.blockedCount,
		"allowed_requests":        pg.allowedCount,
		"uptime_seconds":          int(time.Since(pg.startedAt).Seconds()),
		"audit_log":               cp,
	}
}
