package server

import (
	"os"
	"strings"
	"testing"

	"jovqo-ime/internal/config"
)

// The control-center OTA card regressions behind "确认更新后看不到
// 进度条": the card must be shown synchronously in the click handler
// before the apply/check fetch, a stale idle snapshot must not hide
// it mid-run, polls must not overlap, cancel must give immediate
// explicit feedback, and reopening the page mid-update must resume
// the card. These are static checks on the shipped web assets (the
// same files embedded into the binary).
func TestOTAProgressUIRegressions(t *testing.T) {
	appJS, err := os.ReadFile("../../web/app.js")
	if err != nil {
		t.Fatal(err)
	}
	js := string(appJS)

	applyAt := strings.Index(js, "async function applyUpdate()")
	if applyAt < 0 {
		t.Fatal("applyUpdate not found")
	}
	applyBody := js[applyAt:]
	showAt := strings.Index(applyBody, "showOTAProgressOptimistic(res.latest_version")
	fetchAt := strings.Index(applyBody, "api('/api/ota/apply'")
	if showAt < 0 || fetchAt < 0 || showAt > fetchAt {
		t.Fatalf("progress card must render synchronously before the apply fetch (show=%d fetch=%d)", showAt, fetchAt)
	}
	confirmAt := strings.Index(applyBody, "window.confirm")
	if confirmAt < 0 || confirmAt > showAt {
		t.Fatal("optimistic card must appear only after the user confirms")
	}

	checkAt := strings.Index(js, "async function checkForUpdate()")
	checkBody := js[checkAt:]
	if strings.Index(checkBody, "showOTAProgressOptimistic('')") > strings.Index(checkBody, "api('/api/ota/check'") {
		t.Fatal("check must show the progress card before its fetch")
	}

	for _, want := range []string{
		"if (state.otaBusy && !force) return;",                 // stale idle cannot hide the card
		"otaIsTerminal(prog) && !state.otaSawActive",           // stale terminal from a previous run ignored
		"prog.seq < state.otaLastSeq",                          // out-of-order polls dropped
		"if (state.otaPollInFlight) return state.otaProgress;", // polls never overlap
		"state.otaPollTimer = setTimeout(tick, 500);",          // throttled timeout chain, not setInterval
		"resumeOTAProgressIfActive();",                         // page reopen mid-update resumes the card
		"t('ota_cancelling')",                                  // cancel gives immediate explicit feedback
		"t('ota_cancel_refused')",                              // refused cancel is explicit too
		"err.data.progress",                                    // authoritative snapshot from error responses
		"stage === 'checking'",                                 // indeterminate bar while checking
	} {
		if !strings.Contains(js, want) {
			t.Errorf("app.js missing OTA progress guard: %s", want)
		}
	}
	if strings.Contains(js, "setInterval(pollOTAProgressOnce") {
		t.Error("OTA polling must not use overlapping setInterval")
	}

	i18n, err := os.ReadFile("../../web/i18n.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"ota_cancelling:", "ota_cancel_refused:"} {
		if n := strings.Count(string(i18n), key); n != 2 {
			t.Errorf("i18n key %s appears %d times, want 2 (zh-CN + en)", key, n)
		}
	}
	// Displayed version strings stay in sync with the version constant.
	if !strings.Contains(string(i18n), "v"+config.Version) {
		t.Errorf("i18n version_line does not mention v%s", config.Version)
	}
	index, err := os.ReadFile("../../web/index.html")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(index), "v"+config.Version) {
		t.Errorf("index.html version line does not mention v%s", config.Version)
	}
	if !strings.Contains(string(index), `id="otaProgress"`) {
		t.Error("index.html missing the static OTA progress card element")
	}
}
