package engine

import (
	"strings"
	"testing"

	"jovqo-ime/internal/config"
	"jovqo-ime/internal/data"
)

func setupTestEngine(t *testing.T) (*Engine, config.Config) {
	t.Helper()
	ds, err := data.LoadAll()
	if err != nil {
		t.Fatalf("LoadAll failed: %v", err)
	}
	eng, err := NewEngine(ds, t.TempDir())
	if err != nil {
		t.Fatalf("NewEngine failed: %v", err)
	}
	return eng, *config.DefaultConfig()
}

func hasCandidate(cands []Candidate, text string) bool {
	for _, c := range cands {
		if c.Text == text {
			return true
		}
	}
	return false
}

func TestPinyinAndViterbiSentence(t *testing.T) {
	eng, cfg := setupTestEngine(t)

	// Basic word
	r := eng.Query("nihao", cfg)
	if len(r.Candidates) == 0 || r.Candidates[0].Text != "你好" {
		t.Fatalf("expected 你好 first for nihao, got %+v", r.Candidates[:minInt(5, len(r.Candidates))])
	}

	// Apostrophe disambiguation
	r = eng.Query("xi'an", cfg)
	if !hasCandidate(r.Candidates[:minInt(5, len(r.Candidates))], "西安") {
		t.Fatalf("expected 西安 in top 5 for xi'an, got %+v", r.Candidates[:minInt(5, len(r.Candidates))])
	}

	// Full sentence decoding (both exact and pure Viterbi unseen multi-phrase composition)
	r = eng.Query("woxiangqubeijing", cfg)
	if !hasCandidate(r.Candidates[:minInt(3, len(r.Candidates))], "我想去北京") {
		t.Fatalf("expected 我想去北京 in top 3, got %+v", r.Candidates[:minInt(5, len(r.Candidates))])
	}
	r = eng.Query("woyaoqubeijinglvxing", cfg)
	if len(r.Candidates) == 0 || r.Candidates[0].Text != "我要去北京旅行" {
		t.Fatalf("Viterbi expected 我要去北京旅行 first, got %+v", r.Candidates[:minInt(4, len(r.Candidates))])
	}
	r = eng.Query("woxihuanshensonglv", cfg)
	if len(r.Candidates) == 0 || r.Candidates[0].Text != "我喜欢深松绿" {
		t.Fatalf("Viterbi expected 我喜欢深松绿 first, got %+v", r.Candidates[:minInt(4, len(r.Candidates))])
	}

	// Jianpin (initial abbreviation)
	r = eng.Query("srf", cfg)
	if !hasCandidate(r.Candidates[:minInt(5, len(r.Candidates))], "输入法") {
		t.Fatalf("expected 输入法 for srf, got %+v", r.Candidates[:minInt(5, len(r.Candidates))])
	}
}

func TestShuangpinSchemes(t *testing.T) {
	eng, cfg := setupTestEngine(t)
	cfg.InputMode = config.ModeShuangpin
	cfg.ShuangpinScheme = config.SPXiaohe

	// Xiaohe: ni=ni, hc=hao (h + c=ao) -> nihc => 你好
	r := eng.Query("nihc", cfg)
	if !hasCandidate(r.Candidates[:minInt(5, len(r.Candidates))], "你好") {
		t.Fatalf("Xiaohe nihc expected 你好, display=%s cands=%+v", r.DisplayCode, r.Candidates[:minInt(5, len(r.Candidates))])
	}

	// Xiaohe: vs=zhong (v=zh, s=ong), go=guo (g, o=uo) -> vsgo => 中国
	r = eng.Query("vsgo", cfg)
	if !hasCandidate(r.Candidates[:minInt(5, len(r.Candidates))], "中国") {
		t.Fatalf("Xiaohe vsgo expected 中国, display=%s cands=%+v", r.DisplayCode, r.Candidates[:minInt(5, len(r.Candidates))])
	}

	// Ziranma: ni=ni, hk=hao (h + k=ao) -> nihk => 你好
	cfg.ShuangpinScheme = config.SPZiranma
	r = eng.Query("nihk", cfg)
	if !hasCandidate(r.Candidates[:minInt(5, len(r.Candidates))], "你好") {
		t.Fatalf("Ziranma nihk expected 你好, display=%s cands=%+v", r.DisplayCode, r.Candidates[:minInt(5, len(r.Candidates))])
	}
}

func TestWubi86And98(t *testing.T) {
	eng, cfg := setupTestEngine(t)
	cfg.InputMode = config.ModeWubi86

	// Wubi86: 'k' -> 中, 'khlg' -> 中国, 'wqi' -> 你
	r := eng.Query("k", cfg)
	if !hasCandidate(r.Candidates[:minInt(5, len(r.Candidates))], "中") {
		t.Fatalf("Wubi86 'k' expected 中, got %+v", r.Candidates[:minInt(5, len(r.Candidates))])
	}
	r = eng.Query("khlg", cfg)
	if !hasCandidate(r.Candidates[:minInt(5, len(r.Candidates))], "中国") {
		t.Fatalf("Wubi86 'khlg' expected 中国, got %+v", r.Candidates[:minInt(5, len(r.Candidates))])
	}

	// Wildcard reverse lookup: z + nihao
	r = eng.Query("znihao", cfg)
	if !hasCandidate(r.Candidates[:minInt(5, len(r.Candidates))], "你好") {
		t.Fatalf("Wubi86 reverse lookup znihao expected 你好, got %+v", r.Candidates[:minInt(5, len(r.Candidates))])
	}

	// Wubi98: 'a' -> 工
	cfg.InputMode = config.ModeWubi98
	r = eng.Query("a", cfg)
	if !hasCandidate(r.Candidates[:minInt(5, len(r.Candidates))], "工") {
		t.Fatalf("Wubi98 'a' expected 工, got %+v", r.Candidates[:minInt(5, len(r.Candidates))])
	}
}

func TestFuzzyAndTypoCorrection(t *testing.T) {
	eng, cfg := setupTestEngine(t)

	// Fuzzy Pinyin: z/zh + in/ing -> "zongguo" => 中国
	cfg.Fuzzy.Enabled = true
	cfg.Fuzzy.ZZh = true
	r := eng.Query("zongguo", cfg)
	if !hasCandidate(r.Candidates[:minInt(8, len(r.Candidates))], "中国") {
		t.Fatalf("Fuzzy zongguo expected 中国, got %+v", r.Candidates[:minInt(8, len(r.Candidates))])
	}

	// Typo Correction: transposition "nihoa" -> 你好, "zhonggou" -> 中国
	cfg.Fuzzy.Enabled = false
	cfg.SmartCorrection = true
	r = eng.Query("nihoa", cfg)
	if !hasCandidate(r.Candidates[:minInt(5, len(r.Candidates))], "你好") {
		t.Fatalf("Typo nihoa expected 你好, got %+v", r.Candidates[:minInt(5, len(r.Candidates))])
	}
	r = eng.Query("zhonggou", cfg)
	if !hasCandidate(r.Candidates[:minInt(6, len(r.Candidates))], "中国") {
		t.Fatalf("Typo zhonggou expected 中国, got %+v", r.Candidates[:minInt(6, len(r.Candidates))])
	}
}

func TestMixedEnglishQuickPhraseEmojiAssocPrivacy(t *testing.T) {
	eng, cfg := setupTestEngine(t)

	// Mixed English
	r := eng.Query("VSCode", cfg)
	if len(r.Candidates) == 0 || r.Candidates[0].Text != "VSCode" {
		t.Fatalf("Mixed English VSCode expected first, got %+v", r.Candidates[:minInt(3, len(r.Candidates))])
	}
	r = eng.Query("python", cfg)
	if !hasCandidate(r.Candidates[:minInt(4, len(r.Candidates))], "Python") {
		t.Fatalf("Mixed English python expected Python, got %+v", r.Candidates[:minInt(4, len(r.Candidates))])
	}

	// Quick phrase + dynamic macro
	r = eng.Query("jq", cfg)
	if len(r.Candidates) == 0 || r.Candidates[0].Text != "JOVQO 中文输入法" {
		t.Fatalf("Quick phrase jq expected JOVQO 中文输入法, got %+v", r.Candidates[:minInt(3, len(r.Candidates))])
	}
	r = eng.Query("rq", cfg)
	if len(r.Candidates) == 0 || !strings.Contains(r.Candidates[0].Text, "年") {
		t.Fatalf("Dynamic date quick phrase rq failed: %+v", r.Candidates[:minInt(3, len(r.Candidates))])
	}

	// Emoji trigger
	r = eng.Query("kaixin", cfg)
	hasEmoji := false
	for _, c := range r.Candidates {
		if c.Source == "emoji" {
			hasEmoji = true
			break
		}
	}
	if !hasEmoji {
		t.Fatalf("Expected emoji candidate for kaixin, got %+v", r.Candidates[:minInt(8, len(r.Candidates))])
	}

	// Smart Association
	assoc := eng.PredictNext("中国", cfg)
	if !hasCandidate(assoc, "人民") {
		t.Fatalf("Expected 人民 in association for 中国, got %+v", assoc)
	}

	// Smart punctuation
	if got := eng.FormatPunctuation('.', '3', cfg); got != "." {
		t.Fatalf("Expected half-width dot after digit 3, got %q", got)
	}
	if got := eng.FormatPunctuation('.', '好', cfg); got != "。" {
		t.Fatalf("Expected full-width period after Chinese char, got %q", got)
	}

	// Privacy Mode blocks learning
	cfg.Privacy.PrivacyMode = true
	cfg.Privacy.PauseLearningInPriv = true
	if learned := eng.Learn("你好", "测试隐私词", "ce shi yin si ci", cfg); learned {
		t.Fatalf("Learning must be blocked in Privacy Mode")
	}
	if len(eng.ExportUserDict().WordFreq) != 0 {
		t.Fatalf("UserDict must remain empty after Privacy Mode commit")
	}
}
