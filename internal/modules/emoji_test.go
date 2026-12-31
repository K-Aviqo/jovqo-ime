package modules

import (
	"testing"

	"jovqo-ime/internal/config"
	"jovqo-ime/internal/data"
	"jovqo-ime/internal/engine"
)

func TestEmojiMultiTierFallbackResolution(t *testing.T) {
	cases := []struct {
		raw         string
		wantClassic string
		wantKaomoji string
		wantText    string
	}{
		{"🥹", "😢", "(；′⌒`)", "[感动]"},
		{"🫡", "👍", "(￣^￣)ゞ", "[致敬]"},
		{"🫶", "❤", "(づ￣ ³￣)づ", "[比心]"},
		{"🖥️", "💻", "[PC]", "[电脑]"},
		{"👨‍💻", "💻", "(ง •̀_•́)ง", "[程序员]"},
		{"😄", "😄", "(≧▽≦)", "[开心]"},
	}

	for _, tc := range cases {
		rClassic := data.ResolveEmoji(tc.raw, data.EmojiModeClassic)
		if rClassic.Output != tc.wantClassic {
			t.Errorf("%s classic = %q, want %q", tc.raw, rClassic.Output, tc.wantClassic)
		}
		rKao := data.ResolveEmoji(tc.raw, data.EmojiModeKaomoji)
		if rKao.Output != tc.wantKaomoji || !rKao.Degraded {
			t.Errorf("%s kaomoji = %+v, want %q degraded", tc.raw, rKao, tc.wantKaomoji)
		}
		rText := data.ResolveEmoji(tc.raw, data.EmojiModeText)
		if rText.Output != tc.wantText || !rText.Degraded {
			t.Errorf("%s text = %+v, want %q degraded", tc.raw, rText, tc.wantText)
		}
	}

	// Unknown Unicode 15 extended emoji should never return raw tofu in classic mode
	unknownModern := "\U0001FA77" // pink heart (Unicode 15)
	if !data.IsModernOrComplexEmoji(unknownModern) {
		t.Fatalf("expected %q to be detected as modern emoji", unknownModern)
	}
	rUnk := data.ResolveEmoji(unknownModern, data.EmojiModeClassic)
	if !rUnk.Degraded || rUnk.Output == unknownModern || rUnk.Output == "" {
		t.Fatalf("expected unknown modern emoji downgraded in classic mode, got %+v", rUnk)
	}
}

func TestEmojiCatalogCategoriesAndSearchFallback(t *testing.T) {
	ds, err := data.LoadAll()
	if err != nil {
		t.Fatalf("LoadAll: %v", err)
	}
	cat := NewEmojiCatalog(ds)

	// CategoriesForMode(classic) must downgrade modern emojis like 🥹 and 🫡
	classicCats := cat.CategoriesForMode(data.EmojiModeClassic)
	for _, c := range classicCats {
		if c.ID == "kaomoji" || c.ID == "symbols" {
			continue
		}
		for _, item := range c.Items {
			if item == "🥹" || item == "🫡" || item == "🫶" {
				t.Fatalf("modern emoji %q leaked into classic category %s", item, c.ID)
			}
		}
	}

	// Alias expansion fallback ("salute" or "kaixin")
	aliasRes := cat.SearchWithFallback("kaixin", data.EmojiModeKaomoji)
	if len(aliasRes.Items) == 0 {
		t.Fatalf("expected kaomoji results for kaixin, got %+v", aliasRes)
	}

	// Completely unknown query falls back gracefully to kaomoji instead of returning empty
	unknownRes := cat.SearchWithFallback("zzzz_nonexistent_emoji_query", data.EmojiModeAuto)
	if !unknownRes.UsedFallback || unknownRes.FallbackKind != "kaomoji_fallback" || len(unknownRes.Items) == 0 {
		t.Fatalf("expected kaomoji_fallback for unmatched query, got %+v", unknownRes)
	}
}

func TestEngineEmojiTriggerRespectsFallbackMode(t *testing.T) {
	ds, err := data.LoadAll()
	if err != nil {
		t.Fatalf("LoadAll: %v", err)
	}
	eng, err := engine.NewEngine(ds, t.TempDir())
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}

	cfg := *config.DefaultConfig()
	cfg.EmojiTrigger = true
	cfg.EmojiFallbackMode = data.EmojiModeKaomoji
	r := eng.Query("kaixin", cfg)
	foundKaomojiEmoji := false
	for _, c := range r.Candidates {
		if c.Source == "emoji" && (c.Text == "(≧▽≦)" || c.Text == "(｡･ω･｡)" || c.Text == "(・∀・)" || c.Text == "(ﾟ∀ﾟ)") {
			foundKaomojiEmoji = true
			break
		}
	}
	if !foundKaomojiEmoji {
		t.Fatalf("expected kaomoji emoji candidate in kaomoji fallback mode, got %+v", r.Candidates)
	}

	cfg.EmojiFallbackMode = data.EmojiModeText
	r2 := eng.Query("kaixin", cfg)
	foundTextEmoji := false
	for _, c := range r2.Candidates {
		if c.Source == "emoji" && len(c.Text) > 2 && c.Text[0] == '[' {
			foundTextEmoji = true
			break
		}
	}
	if !foundTextEmoji {
		t.Fatalf("expected bracketed text emoji candidate in text fallback mode, got %+v", r2.Candidates)
	}
}
