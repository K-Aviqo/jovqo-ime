package ota

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

type progressLog struct {
	mu    sync.Mutex
	items []Progress
}

func (l *progressLog) add(p Progress) {
	l.mu.Lock()
	l.items = append(l.items, p)
	l.mu.Unlock()
}
func (l *progressLog) all() []Progress {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]Progress(nil), l.items...)
}
func (l *progressLog) stages() []Stage {
	var out []Stage
	for _, p := range l.all() {
		if len(out) == 0 || out[len(out)-1] != p.Stage {
			out = append(out, p.Stage)
		}
	}
	return out
}

// pkgServer serves a package (optionally chunked/blocking) + its .sha256.
func pkgServer(t *testing.T, pkg []byte, shaBody string, pkgHandler http.HandlerFunc) (*httptest.Server, Result) {
	t.Helper()
	mux := http.NewServeMux()
	var srv *httptest.Server
	mux.HandleFunc("/dl/pkg.zip.sha256", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(shaBody))
	})
	mux.HandleFunc("/dl/pkg.zip", pkgHandler)
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, Result{
		Status: StatusUpdate, CurrentVersion: "1.1.3", LatestVersion: "9.9.9",
		AssetName: "pkg.zip", DownloadURL: srv.URL + "/dl/pkg.zip",
		SHA256URL: srv.URL + "/dl/pkg.zip.sha256", Updatable: true,
	}
}

func TestDownloadProgressSequence(t *testing.T) {
	pkg := makePkg(t, map[string]string{"JOVQO-IME.exe": randString(64 << 10)})
	sha := fmt.Sprintf("%s  pkg.zip\n", sha256Hex(pkg))
	_, info := pkgServer(t, pkg, sha, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", fmt.Sprint(len(pkg)))
		fl, _ := w.(http.Flusher)
		for i := 0; i < len(pkg); i += 4096 {
			end := i + 4096
			if end > len(pkg) {
				end = len(pkg)
			}
			_, _ = w.Write(pkg[i:end])
			if fl != nil {
				fl.Flush()
			}
			time.Sleep(15 * time.Millisecond)
		}
	})
	log := &progressLog{}
	dest := t.TempDir()
	path, err := (&Client{}).DownloadVerifiedProgress(context.Background(), info, dest, log.add)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	items := log.all()
	var lastDownload *Progress
	prevPct := -1.0
	for i := range items {
		p := items[i]
		if p.Stage == StageDownloading {
			if p.Percent < prevPct {
				t.Fatalf("percent went backwards: %v after %v", p.Percent, prevPct)
			}
			prevPct = p.Percent
			cp := p
			lastDownload = &cp
			if !p.Cancellable {
				t.Fatal("downloading must be cancellable")
			}
		}
	}
	if lastDownload == nil || lastDownload.Downloaded != int64(len(pkg)) ||
		lastDownload.Total != int64(len(pkg)) || lastDownload.Percent != 100 {
		t.Fatalf("final download snapshot wrong: %+v (pkg %d bytes)", lastDownload, len(pkg))
	}
	if lastDownload.SpeedBps <= 0 {
		t.Fatalf("speed not reported: %+v", lastDownload)
	}
	if lastDownload.ETASeconds < 0 {
		t.Fatalf("eta should be known at end: %+v", lastDownload)
	}
	stages := log.stages()
	if len(stages) != 2 || stages[0] != StageDownloading || stages[1] != StageVerifying {
		t.Fatalf("stage sequence = %v, want [downloading verifying]", stages)
	}
	t.Logf("progress snapshots=%d final=%+v stages=%v", len(items), *lastDownload, stages)
}

func TestDownloadCancelDeletesPartial(t *testing.T) {
	pkg := makePkg(t, map[string]string{"JOVQO-IME.exe": randString(64 << 10)})
	sha := fmt.Sprintf("%s  pkg.zip\n", sha256Hex(pkg))
	started := make(chan struct{}, 1)
	_, info := pkgServer(t, pkg, sha, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", fmt.Sprint(len(pkg)))
		_, _ = w.Write(pkg[:1024])
		if fl, ok := w.(http.Flusher); ok {
			fl.Flush()
		}
		select {
		case started <- struct{}{}:
		default:
		}
		<-r.Context().Done() // trickle-stall until client cancels
	})
	ctx, cancel := context.WithCancel(context.Background())
	log := &progressLog{}
	dest := t.TempDir()
	done := make(chan error, 1)
	go func() {
		_, err := (&Client{}).DownloadVerifiedProgress(ctx, info, dest, log.add)
		done <- err
	}()
	<-started
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("download did not abort after cancel")
	}
	items := log.all()
	if len(items) == 0 || items[len(items)-1].Stage != StageCancelled {
		t.Fatalf("last stage = %v, want cancelled", log.stages())
	}
	entries, _ := os.ReadDir(dest)
	if len(entries) != 0 {
		t.Fatalf("partial file left behind: %v", entries)
	}
	t.Logf("cancelled cleanly, stages=%v", log.stages())
}

func TestDownloadChecksumMismatchReportsFailed(t *testing.T) {
	pkg := makePkg(t, map[string]string{"JOVQO-IME.exe": "NEW"})
	badSHA := fmt.Sprintf("%s  pkg.zip\n", sha256Hex([]byte("other")))
	_, info := pkgServer(t, pkg, badSHA, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(pkg)
	})
	log := &progressLog{}
	_, err := (&Client{}).DownloadVerifiedProgress(context.Background(), info, t.TempDir(), log.add)
	if !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("err = %v, want ErrChecksumMismatch", err)
	}
	items := log.all()
	last := items[len(items)-1]
	if last.Stage != StageFailed || last.Downloaded != int64(len(pkg)) {
		t.Fatalf("failed snapshot wrong: %+v", last)
	}
}

func TestApplyProgressStages(t *testing.T) {
	pkg := makePkg(t, map[string]string{"JOVQO-IME.exe": "NEW", "JOVQO-TSF-x64.dll": "NEWDLL"})
	staged := filepath.Join(t.TempDir(), "pkg.zip")
	if err := os.WriteFile(staged, pkg, 0o644); err != nil {
		t.Fatal(err)
	}
	install := t.TempDir()
	writeInstall(t, install)
	log := &progressLog{}
	res, err := Apply(ApplyOptions{Confirmed: true, StagedPath: staged, InstallDir: install, OnProgress: log.add})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Replaced {
		t.Fatal("not replaced")
	}
	stages := log.stages()
	want := []Stage{StageBackingUp, StageInstalling, StageDone}
	if fmt.Sprint(stages) != fmt.Sprint(want) {
		t.Fatalf("stages = %v, want %v", stages, want)
	}
	items := log.all()
	if items[len(items)-1].Percent != 100 {
		t.Fatalf("done percent = %v", items[len(items)-1].Percent)
	}
	for _, p := range items {
		if p.Cancellable {
			t.Fatalf("backup/install must not be cancellable: %+v", p)
		}
	}
}

func TestTrackerCancelGating(t *testing.T) {
	tr := NewTracker()
	if tr.Snapshot().Stage != StageIdle || tr.Cancel() {
		t.Fatal("idle tracker must not be cancellable")
	}
	ctx, cancel := context.WithCancel(context.Background())
	tr.Begin("9.9.9", cancel)
	tr.Report(Progress{Stage: StageDownloading, Downloaded: 50, Total: 100, ETASeconds: 1, Cancellable: true})
	snap := tr.Snapshot()
	if snap.Percent != 50 || snap.Version != "9.9.9" {
		t.Fatalf("snapshot wrong: %+v", snap)
	}
	if !tr.Cancel() {
		t.Fatal("downloading should be cancellable")
	}
	select {
	case <-ctx.Done():
	default:
		t.Fatal("context not cancelled")
	}
	// Once installing, cancel is refused and touches nothing.
	ctx2, cancel2 := context.WithCancel(context.Background())
	tr.Begin("9.9.9", cancel2)
	tr.Report(Progress{Stage: StageInstalling, Percent: 50, ETASeconds: -1})
	if tr.Cancel() {
		t.Fatal("installing must not be cancellable")
	}
	select {
	case <-ctx2.Done():
		t.Fatal("install context wrongly cancelled")
	default:
	}
	tr.Report(Progress{Stage: StageDone, ETASeconds: 0})
	if tr.Snapshot().Percent != 100 || tr.Cancel() {
		t.Fatalf("done snapshot wrong: %+v", tr.Snapshot())
	}
}

// randString returns incompressible content so zip packages stay large.
func randString(n int) string {
	r := rand.New(rand.NewSource(42))
	b := make([]byte, n)
	_, _ = r.Read(b)
	return string(b)
}

// Seq must increase with every snapshot (including Cancel's immediate
// cancelling mark) so the UI can drop out-of-order poll responses, and
// a cancel must be visible in the snapshot at once — not only after
// the run unwinds — without late download reports resurrecting a
// cancellable state.
func TestTrackerSeqMonotonicAndCancelling(t *testing.T) {
	tr := NewTracker()
	_, cancel := context.WithCancel(context.Background())
	tr.Begin("9.9.9", cancel)
	first := tr.Snapshot()
	if first.Stage != StageChecking || first.Seq == 0 {
		t.Fatalf("begin snapshot wrong: %+v", first)
	}
	tr.Report(Progress{Stage: StageDownloading, Downloaded: 10, Total: 100, ETASeconds: 1, Cancellable: true})
	dl := tr.Snapshot()
	if dl.Seq <= first.Seq {
		t.Fatalf("seq not monotonic: begin=%d downloading=%d", first.Seq, dl.Seq)
	}
	if !tr.Cancel() {
		t.Fatal("downloading should be cancellable")
	}
	cancelling := tr.Snapshot()
	if !cancelling.Cancelling || cancelling.Cancellable || cancelling.Seq <= dl.Seq {
		t.Fatalf("cancel not marked immediately: %+v", cancelling)
	}
	if tr.Cancel() {
		t.Fatal("second cancel while cancelling must be refused")
	}
	// Late byte-count report from the aborting download.
	tr.Report(Progress{Stage: StageDownloading, Downloaded: 20, Total: 100, ETASeconds: 1, Cancellable: true})
	late := tr.Snapshot()
	if !late.Cancelling || late.Cancellable || late.Seq <= cancelling.Seq {
		t.Fatalf("late report resurrected cancellable state: %+v", late)
	}
	tr.Report(Progress{Stage: StageCancelled, Percent: 20, ETASeconds: -1, Error: "context canceled"})
	done := tr.Snapshot()
	if done.Cancelling || done.Cancellable || done.Seq <= late.Seq {
		t.Fatalf("terminal snapshot wrong: %+v", done)
	}
	// Package size survives byte-less terminal reports.
	tr.Report(Progress{Stage: StageVerifying, Downloaded: 100, Total: 100, Percent: 100, ETASeconds: -1, Cancellable: true})
	tr.Report(Progress{Stage: StageDone, ETASeconds: 0})
	if snap := tr.Snapshot(); snap.Downloaded != 100 || snap.Total != 100 || snap.Percent != 100 {
		t.Fatalf("done snapshot lost package size: %+v", snap)
	}
	// A new run starts clean but keeps seq monotonic across runs.
	_, cancel2 := context.WithCancel(context.Background())
	tr.Begin("9.9.10", cancel2)
	next := tr.Snapshot()
	if next.Cancelling || next.Version != "9.9.10" || next.Seq <= done.Seq {
		t.Fatalf("new run snapshot wrong: %+v (prev seq %d)", next, done.Seq)
	}
}
