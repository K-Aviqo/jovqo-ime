package ota

import (
	"context"
	"errors"
	"sync"
	"time"
)

// Stage is one step of the OTA pipeline shown in the control center:
// checking -> downloading -> verifying -> backing_up -> installing ->
// done, with failed / cancelled as terminal alternatives. StageIdle is
// the state before any update has run in this process.
type Stage string

const (
	StageIdle        Stage = "idle"
	StageChecking    Stage = "checking"
	StageDownloading Stage = "downloading"
	StageVerifying   Stage = "verifying"
	StageBackingUp   Stage = "backing_up"
	StageInstalling  Stage = "installing"
	StageDone        Stage = "done"
	StageFailed      Stage = "failed"
	StageCancelled   Stage = "cancelled"
)

// Progress is a point-in-time snapshot of an OTA run. Downloaded/Total
// are package bytes (Total is 0 when the server sent no Content-Length);
// Percent is 0-100 (0 while Total is unknown, 100 at StageDone).
// SpeedBps is the smoothed download rate in bytes/second and
// ETASeconds the estimated remaining download time (-1 = unknown).
// Cancellable is true only while a download/check can still be aborted;
// once backup/install starts the update runs to completion (or rolls
// back) so it can never leave a half-replaced install.
type Progress struct {
	Stage   Stage  `json:"stage"`
	Version string `json:"version,omitempty"`
	// Source is the download route ("direct" or a mirror host such
	// as "gh-proxy.com"); it changes when a failed download falls
	// back to the next source and progress resets to zero.
	Source      string  `json:"source,omitempty"`
	Downloaded  int64   `json:"downloaded"`
	Total       int64   `json:"total"`
	Percent     float64 `json:"percent"`
	SpeedBps    float64 `json:"speed_bps"`
	ETASeconds  float64 `json:"eta_seconds"`
	Cancellable bool    `json:"cancellable"`
	// Cancelling is true after the user asked to cancel but before
	// the run has actually unwound to StageCancelled, so the UI can
	// show "cancelling…" and keep the cancel button disabled instead
	// of snapping back to a cancellable-looking download.
	Cancelling bool   `json:"cancelling,omitempty"`
	Error      string `json:"error,omitempty"`
	UpdatedAt  string `json:"updated_at,omitempty"`
	// Seq increases monotonically with every snapshot this process
	// reports, so the UI can drop out-of-order poll responses instead
	// of letting a stale idle/terminal snapshot hide a live card.
	Seq uint64 `json:"seq"`
}

// Active reports whether an update is currently running.
func (p Progress) Active() bool {
	switch p.Stage {
	case StageChecking, StageDownloading, StageVerifying, StageBackingUp, StageInstalling:
		return true
	}
	return false
}

// ProgressFunc receives progress snapshots. It is called from the
// goroutine running the update; implementations must be fast and
// goroutine-safe (Tracker.Report is).
type ProgressFunc func(Progress)

func percentOf(downloaded, total int64) float64 {
	if total <= 0 {
		return 0
	}
	p := float64(downloaded) / float64(total) * 100
	if p < 0 {
		return 0
	}
	if p > 100 {
		return 100
	}
	return p
}

// Tracker holds the current OTA progress plus the cancel function for
// the in-flight run, so the HTTP layer can expose progress polling and
// a cancel endpoint while apply runs. Safe for concurrent use.
type Tracker struct {
	mu         sync.Mutex
	cur        Progress
	cancel     context.CancelFunc
	cancelling bool
	seq        uint64
	now        func() time.Time
}

func NewTracker() *Tracker {
	return &Tracker{cur: Progress{Stage: StageIdle, ETASeconds: -1}, now: time.Now}
}

// Begin starts a run: it resets the snapshot to checking and records
// cancel so Cancel can abort the run's context.
func (t *Tracker) Begin(version string, cancel context.CancelFunc) {
	t.mu.Lock()
	t.cancel = cancel
	t.cancelling = false
	t.cur = Progress{Stage: StageIdle, ETASeconds: -1, Seq: t.seq} // no stale version/source from a prior run
	t.mu.Unlock()
	t.Report(Progress{Stage: StageChecking, Version: version, ETASeconds: -1, Cancellable: true})
}

// Report stores p as the current snapshot, filling Percent (when the
// caller left it unset during a byte-counted stage), UpdatedAt, and
// clearing the cancel hook at terminal stages.
func (t *Tracker) Report(p Progress) {
	if p.Percent == 0 && p.Total > 0 && (p.Stage == StageDownloading || p.Stage == StageVerifying) {
		p.Percent = percentOf(p.Downloaded, p.Total)
	}
	if p.Stage == StageDone {
		p.Percent = 100
		p.SpeedBps = 0
		p.ETASeconds = 0
	}
	if p.Stage == StageFailed || p.Stage == StageCancelled {
		p.SpeedBps = 0
		p.ETASeconds = -1
	}
	if !p.Active() {
		p.Cancellable = false
	}
	now := time.Now
	if t.now != nil {
		now = t.now
	}
	p.UpdatedAt = now().UTC().Format(time.RFC3339)
	t.mu.Lock()
	// Keep the target version/source across stage reports that omit them.
	if p.Version == "" {
		p.Version = t.cur.Version
	}
	if p.Source == "" {
		p.Source = t.cur.Source
	}
	// Keep the verified package size across backup/install/done
	// reports that omit byte counts (downloading reports are exempt:
	// a source switch deliberately resets progress to zero).
	switch p.Stage {
	case StageBackingUp, StageInstalling, StageDone, StageFailed, StageCancelled:
		if p.Downloaded == 0 {
			p.Downloaded = t.cur.Downloaded
		}
		if p.Total == 0 {
			p.Total = t.cur.Total
		}
	}
	if !p.Active() {
		t.cancelling = false
	}
	if t.cancelling {
		// Late byte-count reports from the aborting download must not
		// resurrect a cancellable-looking state.
		p.Cancellable = false
		p.Cancelling = true
	}
	t.seq++
	p.Seq = t.seq
	t.cur = p
	if !p.Active() {
		t.cancel = nil
	}
	t.mu.Unlock()
}

// Snapshot returns the current progress.
func (t *Tracker) Snapshot() Progress {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.cur
}

// Cancel aborts the in-flight run, if any. It returns false when
// nothing is running or the run has passed the cancellable stages
// (backup/install), in which case nothing is touched.
func (t *Tracker) Cancel() bool {
	t.mu.Lock()
	cancel := t.cancel
	cancellable := t.cur.Cancellable && t.cur.Active() && !t.cancelling
	if cancellable {
		// Mark immediately: the snapshot returned to the caller (and
		// any poll before the run unwinds) already shows cancelling
		// and no longer offers cancel.
		t.cancelling = true
		t.cur.Cancellable = false
		t.cur.Cancelling = true
		t.seq++
		t.cur.Seq = t.seq
	}
	t.mu.Unlock()
	if cancel == nil || !cancellable {
		return false
	}
	cancel()
	return true
}

// progressWriter counts downloaded bytes and reports throttled
// snapshots with a smoothed (EMA) speed and ETA.
type progressWriter struct {
	fn         ProgressFunc
	version    string
	source     string
	total      int64
	downloaded int64
	start      time.Time
	lastAt     time.Time
	lastBytes  int64
	speed      float64 // EMA bytes/sec
	now        func() time.Time
}

func newProgressWriter(fn ProgressFunc, version string, total int64, source string) *progressWriter {
	now := time.Now
	t := now()
	return &progressWriter{fn: fn, version: version, source: source, total: total, start: t, lastAt: t, now: now}
}

func (w *progressWriter) Write(p []byte) (int, error) {
	n := len(p)
	w.downloaded += int64(n)
	w.maybeReport(false)
	return n, nil
}

// finish emits the final download snapshot (100% when total known).
func (w *progressWriter) finish() { w.maybeReport(true) }

func (w *progressWriter) maybeReport(force bool) {
	if w.fn == nil {
		return
	}
	now := w.now()
	elapsed := now.Sub(w.lastAt)
	// Always report the first chunk so a slow download shows bytes
	// immediately instead of sitting at 0 until the throttle window.
	if !force && w.lastBytes > 0 && elapsed < 100*time.Millisecond && w.downloaded < w.total {
		return
	}
	if elapsed > 0 {
		inst := float64(w.downloaded-w.lastBytes) / elapsed.Seconds()
		if w.speed == 0 {
			w.speed = inst
		} else {
			w.speed = 0.7*w.speed + 0.3*inst
		}
		w.lastAt = now
		w.lastBytes = w.downloaded
	}
	eta := -1.0
	if w.total > 0 && w.speed > 0 {
		eta = float64(w.total-w.downloaded) / w.speed
		if eta < 0 {
			eta = 0
		}
	}
	total := w.total
	if total < 0 {
		total = 0
	}
	w.fn(Progress{
		Stage:       StageDownloading,
		Version:     w.version,
		Source:      w.source,
		Downloaded:  w.downloaded,
		Total:       total,
		Percent:     percentOf(w.downloaded, total),
		SpeedBps:    w.speed,
		ETASeconds:  eta,
		Cancellable: true,
	})
}

// emit is a nil-safe progress callback helper.
func emit(fn ProgressFunc, p Progress) {
	if fn != nil {
		fn(p)
	}
}

// failStage maps an error to failed/cancelled and reports it.
func failStage(fn ProgressFunc, version string, downloaded, total int64, err error) {
	stage := StageFailed
	if err != nil && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) {
		stage = StageCancelled
	}
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	emit(fn, Progress{
		Stage: stage, Version: version, Downloaded: downloaded, Total: total,
		Percent: percentOf(downloaded, total), ETASeconds: -1, Error: msg,
	})
}
