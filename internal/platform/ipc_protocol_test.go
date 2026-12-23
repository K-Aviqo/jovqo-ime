package platform

import (
	"encoding/json"
	"testing"

	"jovqo-ime/internal/config"
	"jovqo-ime/internal/data"
	"jovqo-ime/internal/engine"
	"jovqo-ime/internal/modules"
)

func TestTSFIPCProtocol(t *testing.T) {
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
	h := NewIPCHandler(Deps{
		CfgMgr:    cfgMgr,
		Engine:    eng,
		Clipboard: modules.NewClipboardManager(dir),
		Privacy:   modules.NewPrivacyGuard(),
	}, nil, nil)

	// 1. Status
	var st IPCResponse
	_ = json.Unmarshal([]byte(h.HandleLine(`{"op":"status"}`)), &st)
	if !st.OK || !st.ChineseMode || st.ModeLabel != "拼音" {
		t.Fatalf("unexpected status: %+v", st)
	}

	// 2. Query
	var qr IPCResponse
	_ = json.Unmarshal([]byte(h.HandleLine(`{"op":"query","raw":"nihao"}`)), &qr)
	if !qr.OK || len(qr.Candidates) == 0 || qr.Candidates[0].Text != "你好" {
		t.Fatalf("unexpected query: %+v", qr)
	}

	// 3. Punctuation (digit vs Chinese context)
	var pr IPCResponse
	_ = json.Unmarshal([]byte(h.HandleLine(`{"op":"punctuation","char":".","prev_char":"好"}`)), &pr)
	if pr.Output != "。" {
		t.Fatalf("expected 。, got %q", pr.Output)
	}
	_ = json.Unmarshal([]byte(h.HandleLine(`{"op":"punctuation","char":".","prev_char":"3"}`)), &pr)
	if pr.Output != "." {
		t.Fatalf("expected ., got %q", pr.Output)
	}

	// 4. Toggle Lang & Privacy
	var tl IPCResponse
	_ = json.Unmarshal([]byte(h.HandleLine(`{"op":"toggle_lang"}`)), &tl)
	if tl.ChineseMode {
		t.Fatalf("expected chinese_mode toggled to false")
	}
	var tp IPCResponse
	_ = json.Unmarshal([]byte(h.HandleLine(`{"op":"toggle_privacy"}`)), &tp)
	if !tp.PrivacyMode {
		t.Fatalf("expected privacy_mode toggled to true")
	}

	// 5. Pending Commit Queue (Handwriting / Voice / Emoji / Clipboard -> TSF)
	h.EnqueueCommit("深松绿液态金🌲")
	var pc IPCResponse
	_ = json.Unmarshal([]byte(h.HandleLine(`{"op":"poll_pending"}`)), &pc)
	if pc.Text != "深松绿液态金🌲" {
		t.Fatalf("expected pending commit text, got %q", pc.Text)
	}
	var pc2 IPCResponse
	_ = json.Unmarshal([]byte(h.HandleLine(`{"op":"poll_pending"}`)), &pc2)
	if pc2.Text != "" {
		t.Fatalf("expected empty queue after pop, got %q", pc2.Text)
	}
}
