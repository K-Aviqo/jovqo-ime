package server

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"jovqo-ime/internal/config"
	"jovqo-ime/internal/ota"
)

// OTA update endpoints. Checking only happens when the user clicks
// "检查更新" in the control center (POST, never on startup or page
// load), preserving the zero-telemetry / zero-background-network
// promise. Applying re-checks the release server-side — download URLs
// and versions sent by the client are never trusted — and requires an
// explicit confirmed=true from the confirmation dialog.

func (a *App) otaClient() *ota.Client {
	if a.OTAClient != nil {
		return a.OTAClient
	}
	return &ota.Client{}
}

func (a *App) handleOTACheck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	tracker := a.otaProgress()
	report := !tracker.Snapshot().Active()
	if report {
		tracker.Report(ota.Progress{Stage: ota.StageChecking, ETASeconds: -1})
	}
	res := a.otaClient().CheckLatestContext(r.Context(), config.Version)
	if report {
		stage := ota.StageIdle
		if res.Status == ota.StatusError {
			stage = ota.StageFailed
		}
		tracker.Report(ota.Progress{Stage: stage, Version: res.LatestVersion, ETASeconds: -1, Error: res.Error})
	}
	writeJSON(w, http.StatusOK, res)
}

// handleOTAProgress exposes the current OTA stage/percent/speed/ETA
// for the control-center progress bar. Local-only, no network.
func (a *App) handleOTAProgress(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "GET required")
		return
	}
	writeJSON(w, http.StatusOK, a.otaProgress().Snapshot())
}

// handleOTACancel aborts an in-flight check/download. Backup/install
// are not cancellable (they complete or roll back), so cancelling then
// is refused with 409 and nothing is touched.
func (a *App) handleOTACancel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	if !a.otaProgress().Cancel() {
		writeJSON(w, http.StatusConflict, map[string]interface{}{
			"ok": false, "progress": a.otaProgress().Snapshot(),
			"error": "no cancellable update in progress",
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok": true, "progress": a.otaProgress().Snapshot(),
	})
}

func (a *App) handleOTAApply(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req struct {
		Confirmed bool `json:"confirmed"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if !req.Confirmed {
		writeErr(w, http.StatusBadRequest, ota.ErrNotConfirmed.Error())
		return
	}
	if !a.otaMu.TryLock() {
		writeErr(w, http.StatusConflict, "an update is already in progress")
		return
	}
	defer a.otaMu.Unlock()

	// Background context: closing the control center must not kill the
	// download; only the cancel endpoint (or the timeout) aborts it.
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	tracker := a.otaProgress()
	tracker.Begin("", cancel)

	// Re-check server-side; never trust client-supplied URLs/versions.
	check := a.otaClient().CheckLatestContext(ctx, config.Version)
	if check.Status != ota.StatusUpdate || !check.Updatable {
		stage := ota.StageFailed
		if ctx.Err() != nil {
			stage = ota.StageCancelled
		}
		tracker.Report(ota.Progress{Stage: stage, Version: check.LatestVersion, ETASeconds: -1, Error: check.Error})
		writeJSON(w, http.StatusConflict, map[string]interface{}{
			"ok": false, "check": check, "progress": tracker.Snapshot(),
			"error": "no updatable release: " + check.Error,
		})
		return
	}
	tracker.Report(ota.Progress{Stage: ota.StageChecking, Version: check.LatestVersion, ETASeconds: -1, Cancellable: true})

	downloadDir := filepath.Join(a.CfgMgr.DataDir(), "ota-download")
	staged, err := a.otaClient().DownloadVerifiedProgress(ctx, check, downloadDir, tracker.Report)
	if err != nil {
		status := http.StatusBadGateway
		if errors.Is(err, context.Canceled) {
			status = http.StatusConflict
		}
		writeJSON(w, status, map[string]interface{}{
			"ok": false, "check": check, "progress": tracker.Snapshot(), "error": err.Error(),
		})
		return
	}
	if ctx.Err() != nil { // cancelled between verify and install
		tracker.Report(ota.Progress{Stage: ota.StageCancelled, Version: check.LatestVersion, Percent: 100, ETASeconds: -1, Error: ctx.Err().Error()})
		writeJSON(w, http.StatusConflict, map[string]interface{}{
			"ok": false, "check": check, "progress": tracker.Snapshot(), "error": ctx.Err().Error(),
		})
		return
	}

	installDir := a.InstallDir
	if installDir == "" {
		exe, err := os.Executable()
		if err != nil {
			tracker.Report(ota.Progress{Stage: ota.StageFailed, Version: check.LatestVersion, Percent: 100, ETASeconds: -1, Error: err.Error()})
			writeJSON(w, http.StatusInternalServerError, map[string]interface{}{
				"ok": false, "check": check, "progress": tracker.Snapshot(), "error": err.Error(),
			})
			return
		}
		installDir = filepath.Dir(exe)
	}

	// On Windows the running exe and TSF DLLs loaded into other apps
	// cannot be overwritten, so replacement is deferred to the updater
	// script (waits for exit -> backup -> rename-aside -> replace ->
	// restart, rollback on failure). A directly-specified InstallDir
	// (tests / portable dummy runs) replaces in-process.
	deferToScript := runtime.GOOS == "windows" && a.InstallDir == ""
	if runtime.GOOS != "windows" && a.InstallDir == "" {
		tracker.Report(ota.Progress{Stage: ota.StageFailed, Version: check.LatestVersion, Percent: 100, ETASeconds: -1,
			Error: "OTA apply is only supported on Windows"})
		writeJSON(w, http.StatusNotImplemented, map[string]interface{}{
			"ok": false, "check": check, "progress": tracker.Snapshot(),
			"error": "OTA apply is only supported on Windows; package verified and staged at " + staged,
		})
		return
	}

	applied, err := ota.Apply(ota.ApplyOptions{
		Confirmed:     true,
		StagedPath:    staged,
		InstallDir:    installDir,
		DeferToScript: deferToScript,
		OnProgress:    tracker.Report,
	})
	if err != nil {
		// Apply reports StageFailed via OnProgress; include the
		// snapshot so the UI renders the terminal card from this
		// response instead of polling a possibly stale state.
		writeJSON(w, http.StatusInternalServerError, map[string]interface{}{
			"ok": false, "check": check, "progress": tracker.Snapshot(), "error": err.Error(),
		})
		return
	}

	if applied.Deferred {
		launch := a.LaunchUpdater
		if launch == nil {
			launch = launchUpdaterScript
		}
		if err := launch(applied.ScriptPath); err != nil {
			// Apply already reported StageDone for the staged script;
			// correct the snapshot to failed so no UI keeps showing a
			// successful update that never actually started.
			tracker.Report(ota.Progress{Stage: ota.StageFailed, Version: check.LatestVersion, Percent: 100, ETASeconds: -1,
				Error: "updater script staged but could not start: " + err.Error()})
			writeJSON(w, http.StatusInternalServerError, map[string]interface{}{
				"ok": false, "check": check, "apply": applied, "progress": tracker.Snapshot(),
				"error": "updater script staged but could not start: " + err.Error(),
			})
			return
		}
		// Give the response time to reach the UI, then exit so the
		// updater script can replace files and restart JOVQO.
		if a.OnQuit != nil {
			go func() {
				time.Sleep(800 * time.Millisecond)
				a.OnQuit()
			}()
		}
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok": true, "check": check, "apply": applied, "message": applied.Message,
		"progress": tracker.Snapshot(),
	})
}

// launchUpdaterScript starts the generated .bat detached from this
// process so it survives JOVQO-IME.exe exiting.
func launchUpdaterScript(scriptPath string) error {
	cmd := exec.Command("cmd", "/C", "start", "", scriptPath)
	cmd.Dir = filepath.Dir(scriptPath)
	return cmd.Start()
}
