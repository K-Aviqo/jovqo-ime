package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"jovqo-ime/internal/config"
	"jovqo-ime/internal/data"
)

type regressionCase struct {
	ID                string `json:"id"`
	Category          string `json:"category"`
	Input             string `json:"input"`
	Mode              string `json:"mode"`
	ShuangpinScheme   string `json:"shuangpin_scheme"`
	Fuzzy             bool   `json:"fuzzy"`
	SmartCorrection   bool   `json:"smart_correction"`
	EmojiFallbackMode string `json:"emoji_fallback_mode"`
	ExpectInTop       int    `json:"expect_in_top"`
	Expected          string `json:"expected"`
	ExpectSource      string `json:"expect_source"`
	ExpectPrefix      string `json:"expect_prefix"`
}

func TestRegressionCorpusGoldenCases(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "regression_cases.json"))
	if err != nil {
		t.Fatalf("read regression corpus: %v", err)
	}
	var cases []regressionCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatalf("parse regression corpus: %v", err)
	}
	if len(cases) < 60 {
		t.Fatalf("expected >= 60 golden regression cases, got %d", len(cases))
	}

	eng, baseCfg := setupTestEngine(t)
	var latencies []time.Duration

	for _, tc := range cases {
		tc := tc
		t.Run(tc.ID+"_"+tc.Category, func(t *testing.T) {
			cfg := baseCfg
			if tc.Mode != "" {
				cfg.InputMode = config.InputMode(tc.Mode)
			}
			if tc.ShuangpinScheme != "" {
				cfg.ShuangpinScheme = config.ShuangpinScheme(tc.ShuangpinScheme)
			}
			if tc.Fuzzy {
				cfg.Fuzzy.Enabled = true
				cfg.Fuzzy.ZZh = true
				cfg.Fuzzy.CCh = true
				cfg.Fuzzy.SSh = true
				cfg.Fuzzy.AnAng = true
				cfg.Fuzzy.EnEng = true
				cfg.Fuzzy.InIng = true
			}
			if tc.SmartCorrection {
				cfg.SmartCorrection = true
			}
			if tc.EmojiFallbackMode != "" {
				cfg.EmojiFallbackMode = tc.EmojiFallbackMode
			}

			t0 := time.Now()
			res := eng.Query(tc.Input, cfg)
			latencies = append(latencies, time.Since(t0))

			if len(res.Candidates) == 0 {
				t.Fatalf("case %s (%q): got 0 candidates", tc.ID, tc.Input)
			}
			if tc.Expected != "" {
				top := tc.ExpectInTop
				if top <= 0 || top > len(res.Candidates) {
					top = len(res.Candidates)
				}
				if !hasCandidate(res.Candidates[:top], tc.Expected) {
					t.Fatalf("case %s (%q mode=%s): expected %q in top %d, got %+v",
						tc.ID, tc.Input, tc.Mode, tc.Expected, top, res.Candidates[:top])
				}
			}
			if tc.ExpectSource != "" {
				matched := false
				for _, c := range res.Candidates {
					if c.Source == tc.ExpectSource {
						if tc.ExpectPrefix == "" || strings.HasPrefix(c.Text, tc.ExpectPrefix) {
							matched = true
							break
						}
					}
				}
				if !matched {
					t.Fatalf("case %s (%q): expected candidate with source=%q prefix=%q, got %+v",
						tc.ID, tc.Input, tc.ExpectSource, tc.ExpectPrefix, res.Candidates[:minInt(8, len(res.Candidates))])
				}
			}
		})
	}

	// Verify P95 query latency stays well below 50ms SLO
	sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
	p95 := latencies[(len(latencies)*95)/100]
	if p95 > 50*time.Millisecond {
		t.Fatalf("regression P95 latency exceeded 50ms SLO: %v", p95)
	}
}

func TestRegressionPunctuationPairingAndEdgeInputs(t *testing.T) {
	eng, cfg := setupTestEngine(t)

	// Full-width Chinese punctuation & smart decimal detection
	puncCases := []struct {
		key  byte
		prev rune
		want string
	}{
		{',', '好', "，"},
		{'.', '好', "。"},
		{'.', '9', "."},
		{'?', '吗', "？"},
		{'!', '啊', "！"},
		{':', '说', "："},
		{';', '了', "；"},
		{'(', '中', "（"},
		{')', '中', "）"},
		{'<', '读', "《"},
		{'>', '红', "》"},
	}
	for _, pc := range puncCases {
		if got := eng.FormatPunctuation(pc.key, pc.prev, cfg); got != pc.want {
			t.Errorf("FormatPunctuation(%q, %q) = %q, want %q", pc.key, pc.prev, got, pc.want)
		}
	}

	// Paired quotes alternate open/close cleanly
	q1 := eng.FormatPunctuation('"', '说', cfg)
	q2 := eng.FormatPunctuation('"', '好', cfg)
	if q1 != "“" || q2 != "”" {
		t.Fatalf("double quote pairing broken: %q / %q", q1, q2)
	}

	// Boundary / adversarial inputs must never panic
	edgeInputs := []string{
		"",
		"   ",
		"'",
		"'''",
		"zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz",
		"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		"1234567890!@#$%^&*()",
		strings.Repeat("nihao", 12),
	}
	for _, in := range edgeInputs {
		_ = eng.Query(in, cfg)
	}
}

func TestRegressionLearningPrivacyAndHotwordRollback(t *testing.T) {
	eng, cfg := setupTestEngine(t)

	// 1. User learning boosts selected candidate & persists
	if !eng.Learn("今天", "松金引擎", "song jin yin qing", cfg) {
		t.Fatal("expected normal learning to succeed")
	}
	if !eng.Learn("今天", "松金引擎", "song jin yin qing", cfg) {
		t.Fatal("expected repeated learning to succeed")
	}
	assoc := eng.PredictNext("今天", cfg)
	if !hasCandidate(assoc, "松金引擎") {
		t.Fatalf("expected learned bigram 松金引擎 after 今天, got %+v", assoc)
	}

	// 2. Privacy mode blocks learning completely
	privCfg := cfg
	privCfg.Privacy.PrivacyMode = true
	privCfg.Privacy.PauseLearningInPriv = true
	if eng.Learn("机密", "隐私词条", "yin si ci tiao", privCfg) {
		t.Fatal("privacy mode must block learning")
	}

	// 3. Hotword injection & rollback leaves built-in and learned words intact
	eng.ReplaceHotwords([]data.DictEntry{
		{Word: "临时热词甲", Code: "lin shi re ci jia", Weight: 99000},
	})
	if !hasCandidate(eng.Query("linshirecijia", cfg).Candidates, "临时热词甲") {
		t.Fatal("expected injected hotword in query result")
	}
	eng.ReplaceHotwords(nil)
	if hasCandidate(eng.Query("linshirecijia", cfg).Candidates, "临时热词甲") {
		t.Fatal("rolled-back hotword must not remain in candidates")
	}
	if !hasCandidate(eng.Query("nihao", cfg).Candidates, "你好") {
		t.Fatal("built-in dictionary must stay intact after hotword rollback")
	}
	if !hasCandidate(eng.PredictNext("今天", cfg), "松金引擎") {
		t.Fatal("user learned bigrams must survive hotword rollback")
	}
}

func TestRegressionConcurrentQueryAndHotwordReload(t *testing.T) {
	eng, cfg := setupTestEngine(t)
	var wg sync.WaitGroup

	// Concurrent readers across modes + concurrent hotword swaps (race-detector safe)
	queries := []string{"nihao", "zhongguo", "woxiangqubeijing", "srf", "VSCode", "kaixin"}
	for g := 0; g < 6; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 30; i++ {
				q := queries[(id+i)%len(queries)]
				r := eng.Query(q, cfg)
				if len(r.Candidates) == 0 {
					t.Errorf("concurrent query %q returned empty", q)
				}
			}
		}(g)
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 4; i++ {
			eng.ReplaceHotwords([]data.DictEntry{{Word: "并发热词", Code: "bing fa re ci", Weight: 50000}})
			eng.ReplaceHotwords(nil)
		}
	}()
	wg.Wait()
}
