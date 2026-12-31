package modules

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"jovqo-ime/internal/config"
	"jovqo-ime/internal/data"
	"jovqo-ime/internal/engine"
)

func setupDictTestEnv(t *testing.T) (*engine.Engine, *DictManager, string) {
	t.Helper()
	dir := t.TempDir()
	ds, err := data.LoadAll()
	if err != nil {
		t.Fatalf("LoadAll: %v", err)
	}
	eng, err := engine.NewEngine(ds, dir)
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	return eng, NewDictManager(eng, dir), dir
}

func hasWord(cands []engine.Candidate, word string) bool {
	for _, c := range cands {
		if c.Text == word {
			return true
		}
	}
	return false
}

func TestDictManagerApplySnapshotRollbackAndBuiltin(t *testing.T) {
	eng, dm, dir := setupDictTestEnv(t)
	cfg := *config.DefaultConfig()

	// Learn a user word first — must remain untouched across all dict updates & rollbacks
	eng.Learn("测试", "松金自定义", "song jin zi ding yi", cfg)
	if eng.Stats()["user_learned"].(int) == 0 {
		t.Fatal("expected user_learned > 0")
	}

	// Version 1 hotwords (YAML header style)
	v1Path := filepath.Join(dir, "cand_v1.yaml")
	v1Body := "---\nname: ext\n...\n星链热词甲\txing lian re ci jia\t90000\n松金词库一\tsong jin ci ku yi\t80000\n"
	if err := os.WriteFile(v1Path, []byte(v1Body), 0o600); err != nil {
		t.Fatal(err)
	}
	snap1, err := dm.ApplyFromFile(v1Path, "https://example.local/v1.yaml")
	if err != nil {
		t.Fatalf("ApplyFromFile v1: %v", err)
	}
	if snap1.EntryCount != 2 || eng.ActiveHotwordCount() != 2 {
		t.Fatalf("v1 count mismatch: snap=%+v active=%d", snap1, eng.ActiveHotwordCount())
	}
	r := eng.Query("xinglianrecijia", cfg)
	if !hasWord(r.Candidates, "星链热词甲") {
		t.Fatalf("expected v1 hotword 星链热词甲 in candidates, got %+v", r.Candidates)
	}

	// Version 2 hotwords (introduces a bad/unwanted hotword, removes v1 word)
	v2Path := filepath.Join(dir, "cand_v2.yaml")
	v2Body := "---\nname: ext\n...\n坏热词测试\thuai re ci ce shi\t95000\n"
	if err := os.WriteFile(v2Path, []byte(v2Body), 0o600); err != nil {
		t.Fatal(err)
	}
	snap2, err := dm.ApplyFromFile(v2Path, "https://example.local/v2.yaml")
	if err != nil {
		t.Fatalf("ApplyFromFile v2: %v", err)
	}
	if snap2.ID == snap1.ID {
		t.Fatalf("expected distinct snapshot IDs: %s", snap1.ID)
	}
	if !hasWord(eng.Query("huaireciceshi", cfg).Candidates, "坏热词测试") {
		t.Fatal("expected v2 hotword active before rollback")
	}
	if hasWord(eng.Query("xinglianrecijia", cfg).Candidates, "星链热词甲") {
		t.Fatal("v1 hotword should have been replaced by v2")
	}

	// Reject corrupted/empty v3 update — active v2 must remain untouched
	badPath := filepath.Join(dir, "cand_bad.yaml")
	if err := os.WriteFile(badPath, []byte("<html>404 not found</html>\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := dm.ApplyFromFile(badPath, "https://example.local/bad"); err != ErrEmptyDictionary {
		t.Fatalf("expected ErrEmptyDictionary for corrupt dict, got %v", err)
	}
	if !hasWord(eng.Query("huaireciceshi", cfg).Candidates, "坏热词测试") {
		t.Fatal("active v2 dict was unexpectedly disturbed by rejected bad update")
	}

	// Roll back automatically to previous healthy snapshot (v1)
	restored, err := dm.Rollback("")
	if err != nil {
		t.Fatalf("Rollback previous: %v", err)
	}
	if restored.ID != snap1.ID {
		t.Fatalf("expected rollback to %s, got %s", snap1.ID, restored.ID)
	}
	if !hasWord(eng.Query("xinglianrecijia", cfg).Candidates, "星链热词甲") {
		t.Fatal("expected v1 hotword restored immediately after rollback")
	}
	if hasWord(eng.Query("huaireciceshi", cfg).Candidates, "坏热词测试") {
		t.Fatal("v2 bad hotword must be purged from live engine after rollback")
	}

	// Tampered snapshot file must be rejected by SHA-256 verification on rollback
	tamperSnapPath := filepath.Join(dir, "dict_snapshots", snap2.FileName)
	if err := os.WriteFile(tamperSnapPath, []byte("篡改词\tcuan gai ci\t100\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := dm.Rollback(snap2.ID); err == nil {
		t.Fatal("expected tampered snapshot rollback to fail SHA-256 check")
	}

	// Roll back to pure built-in dictionary (clears hotwords, keeps user learned dict)
	if err := dm.RollbackToBuiltin(); err != nil {
		t.Fatalf("RollbackToBuiltin: %v", err)
	}
	if eng.ActiveHotwordCount() != 0 {
		t.Fatalf("expected 0 active hotwords after RollbackToBuiltin, got %d", eng.ActiveHotwordCount())
	}
	if hasWord(eng.Query("xinglianrecijia", cfg).Candidates, "星链热词甲") {
		t.Fatal("hotword should be cleared after RollbackToBuiltin")
	}
	if eng.Stats()["user_learned"].(int) == 0 {
		t.Fatal("user_dict learned frequencies must survive dictionary rollback")
	}
}

func TestDictManagerUpdateFromURLFailurePreservesHealthyDict(t *testing.T) {
	eng, dm, _ := setupDictTestEnv(t)
	cfg := *config.DefaultConfig()

	serveGood := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if serveGood {
			_, _ = w.Write([]byte("---\n...\n云端热词测试\tyun duan re ci ce shi\t85000\n"))
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	cfg.DictUpdate.SourceURL = srv.URL
	if _, err := dm.UpdateFromURL(cfg); err != nil {
		t.Fatalf("UpdateFromURL good: %v", err)
	}
	if !hasWord(eng.Query("yunduanreciceshi", cfg).Candidates, "云端热词测试") {
		t.Fatal("expected downloaded hotword to be active")
	}

	serveGood = false
	if _, err := dm.UpdateFromURL(cfg); err == nil {
		t.Fatal("expected HTTP 500 update to fail")
	}
	if !hasWord(eng.Query("yunduanreciceshi", cfg).Candidates, "云端热词测试") {
		t.Fatal("healthy dictionary must stay active after failed download")
	}
}
