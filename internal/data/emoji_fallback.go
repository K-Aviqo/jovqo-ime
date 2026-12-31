package data

import (
	"strings"
	"unicode/utf8"
)

// Emoji fallback modes shared by engine and emoji catalog (no circular imports).
const (
	EmojiModeAuto    = "auto"    // Preserve standard emojis; downgrade only known fragile modern/ZWJ emojis when requested
	EmojiModeClassic = "classic" // Downgrade Unicode 13+/14+/15+ and ZWJ/VS16 emojis to widely supported classic Unicode 6.0 emojis
	EmojiModeKaomoji = "kaomoji" // Downgrade to pure-text Kaomoji (zero color-font requirement)
	EmojiModeText    = "text"    // Downgrade to plain bracketed CJK/ASCII text label (safe for legacy terminals/apps)
)

// EmojiFallbackEntry defines multi-tier fallback targets for an emoji.
type EmojiFallbackEntry struct {
	Original      string `json:"original"`
	Classic       string `json:"classic"`
	Kaomoji       string `json:"kaomoji"`
	TextLabel     string `json:"text_label"`
	ModernOrZWJ   bool   `json:"modern_or_zwj"`
}

// EmojiResolution describes the resolved output and fallback metadata.
type EmojiResolution struct {
	Original string `json:"original"`
	Output   string `json:"output"`
	Classic  string `json:"classic"`
	Kaomoji  string `json:"kaomoji"`
	Text     string `json:"text"`
	Mode     string `json:"mode"`
	Degraded bool   `json:"degraded"`
	Reason   string `json:"reason,omitempty"`
}

var emojiFallbackTable = map[string]EmojiFallbackEntry{
	// Unicode 13/14/15 modern emojis prone to tofu boxes on older Windows builds
	"🥹": {Original: "🥹", Classic: "😢", Kaomoji: "(；′⌒`)", TextLabel: "[感动]", ModernOrZWJ: true},
	"🫡": {Original: "🫡", Classic: "👍", Kaomoji: "(￣^￣)ゞ", TextLabel: "[致敬]", ModernOrZWJ: true},
	"🫶": {Original: "🫶", Classic: "❤", Kaomoji: "(づ￣ ³￣)づ", TextLabel: "[比心]", ModernOrZWJ: true},
	"🪴": {Original: "🪴", Classic: "🌱", Kaomoji: "(✿◠‿◠)", TextLabel: "[盆栽]", ModernOrZWJ: true},
	"🫠": {Original: "🫠", Classic: "😅", Kaomoji: "(；´∀`)", TextLabel: "[融化]", ModernOrZWJ: true},
	"🫨": {Original: "🫨", Classic: "😱", Kaomoji: "(ﾟДﾟ;)", TextLabel: "[震惊]", ModernOrZWJ: true},
	"🧋": {Original: "🧋", Classic: "☕", Kaomoji: "( ^^) _旦~~", TextLabel: "[奶茶]", ModernOrZWJ: true},
	"🫰": {Original: "🫰", Classic: "👌", Kaomoji: "(｡•̀ᴗ-)✧", TextLabel: "[比心]", ModernOrZWJ: true},
	// Variation Selector-16 / multi-codepoint emojis prone to glyph split in legacy GDI/terminals
	"❤️":  {Original: "❤️", Classic: "❤", Kaomoji: "(♥ω♥*)", TextLabel: "[爱心]", ModernOrZWJ: true},
	"🖥️": {Original: "🖥️", Classic: "💻", Kaomoji: "[PC]", TextLabel: "[电脑]", ModernOrZWJ: true},
	"⌨️":  {Original: "⌨️", Classic: "💻", Kaomoji: "[KB]", TextLabel: "[键盘]", ModernOrZWJ: true},
	"🎙️": {Original: "🎙️", Classic: "🎤", Kaomoji: "(˘▾˘)~♪", TextLabel: "[麦克风]", ModernOrZWJ: true},
	"🛡️": {Original: "🛡️", Classic: "🔒", Kaomoji: "[盾]", TextLabel: "[盾牌]", ModernOrZWJ: true},
	"🖐️": {Original: "🖐️", Classic: "✋", Kaomoji: "(￣▽￣)ノ", TextLabel: "[手掌]", ModernOrZWJ: true},
	"✌️":  {Original: "✌️", Classic: "✌", Kaomoji: "(≧▽≦)v", TextLabel: "[耶]", ModernOrZWJ: true},
	"✍️":  {Original: "✍️", Classic: "📝", Kaomoji: "( ..)φ", TextLabel: "[写作]", ModernOrZWJ: true},
	"⚙️":  {Original: "⚙️", Classic: "⚙", Kaomoji: "[设置]", TextLabel: "[设置]", ModernOrZWJ: true},
	"☀️":  {Original: "☀️", Classic: "☀", Kaomoji: "(*^▽^*)", TextLabel: "[太阳]", ModernOrZWJ: true},
	"❄️":  {Original: "❄️", Classic: "❄", Kaomoji: "(*￣▽￣)❄", TextLabel: "[雪花]", ModernOrZWJ: true},
	"⚠️":  {Original: "⚠️", Classic: "⚠", Kaomoji: "(!)", TextLabel: "[警告]", ModernOrZWJ: true},
	"👨‍💻": {Original: "👨‍💻", Classic: "💻", Kaomoji: "(ง •̀_•́)ง", TextLabel: "[程序员]", ModernOrZWJ: true},
	// Frequently used classic emojis with kaomoji + text fallbacks
	"😄": {Original: "😄", Classic: "😄", Kaomoji: "(≧▽≦)", TextLabel: "[开心]"},
	"😀": {Original: "😀", Classic: "😀", Kaomoji: "(・∀・)", TextLabel: "[笑脸]"},
	"😂": {Original: "😂", Classic: "😂", Kaomoji: "(ﾟ∀ﾟ)", TextLabel: "[笑哭]"},
	"🤣": {Original: "🤣", Classic: "😂", Kaomoji: "(≧∀≦)ゞ", TextLabel: "[大笑]", ModernOrZWJ: true},
	"😊": {Original: "😊", Classic: "😊", Kaomoji: "(｡･ω･｡)", TextLabel: "[微笑]"},
	"🥰": {Original: "🥰", Classic: "😍", Kaomoji: "(*/ω\\*)", TextLabel: "[喜爱]", ModernOrZWJ: true},
	"🥳": {Original: "🥳", Classic: "🎉", Kaomoji: "ヽ(✿ﾟ▽ﾟ)ノ", TextLabel: "[庆祝]", ModernOrZWJ: true},
	"🤯": {Original: "🤯", Classic: "😱", Kaomoji: "(╯°□°）╯︵ ┻━┻", TextLabel: "[惊呆]", ModernOrZWJ: true},
	"🤔": {Original: "🤔", Classic: "🤔", Kaomoji: "(¬_¬)", TextLabel: "[思考]"},
	"😭": {Original: "😭", Classic: "😭", Kaomoji: "(；′⌒`)", TextLabel: "[大哭]"},
	"👍": {Original: "👍", Classic: "👍", Kaomoji: "(๑•̀ㅂ•́)و✧", TextLabel: "[赞]"},
	"👏": {Original: "👏", Classic: "👏", Kaomoji: "ヾ(◍°∇°◍)ﾉﾞ", TextLabel: "[鼓掌]"},
	"🙏": {Original: "🙏", Classic: "🙏", Kaomoji: "(｡-人-｡)", TextLabel: "[感谢]"},
	"🔥": {Original: "🔥", Classic: "🔥", Kaomoji: "(ง •̀_•́)ง", TextLabel: "[火]"},
	"✨": {Original: "✨", Classic: "✨", Kaomoji: "✧*｡٩(ˊᗜˋ*)و✧*｡", TextLabel: "[闪亮]"},
	"🌲": {Original: "🌲", Classic: "🌲", Kaomoji: "[松]", TextLabel: "[松树]"},
	"👑": {Original: "👑", Classic: "👑", Kaomoji: "[王冠]", TextLabel: "[王冠]"},
	"🎉": {Original: "🎉", Classic: "🎉", Kaomoji: "ヽ(✿ﾟ▽ﾟ)ノ", TextLabel: "[庆祝]"},
	"☕": {Original: "☕", Classic: "☕", Kaomoji: "( ^^) _旦~~", TextLabel: "[咖啡]"},
	"🚀": {Original: "🚀", Classic: "🚀", Kaomoji: "===>", TextLabel: "[火箭]"},
	"✅": {Original: "✅", Classic: "✓", Kaomoji: "[✓]", TextLabel: "[完成]"},
	"❌": {Original: "❌", Classic: "✗", Kaomoji: "[✗]", TextLabel: "[错误]"},
	"💯": {Original: "💯", Classic: "💯", Kaomoji: "[100]", TextLabel: "[满分]"},
}

// NormalizeEmojiFallbackMode validates a mode string, defaulting to EmojiModeAuto.
func NormalizeEmojiFallbackMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case EmojiModeClassic:
		return EmojiModeClassic
	case EmojiModeKaomoji:
		return EmojiModeKaomoji
	case EmojiModeText:
		return EmojiModeText
	default:
		return EmojiModeAuto
	}
}

// IsModernOrComplexEmoji reports whether s contains ZWJ (U+200D), VS16 (U+FE0F),
// skin-tone modifiers, or Unicode 12+/13+/14+/15+ emoji blocks (U+1FA70..U+1FAFF,
// U+1F972..U+1F979, etc.) that commonly render as tofu on older Windows builds.
func IsModernOrComplexEmoji(s string) bool {
	if entry, ok := emojiFallbackTable[s]; ok && entry.ModernOrZWJ {
		return true
	}
	for _, r := range s {
		if r == 0x200D || r == 0xFE0F {
			return true
		}
		if r >= 0x1F3FB && r <= 0x1F3FF { // skin tone modifiers
			return true
		}
		if r >= 0x1FA70 && r <= 0x1FAFF { // Unicode 12-15 Symbols & Pictographs Extended-A
			return true
		}
		if r >= 0x1F972 && r <= 0x1F979 { // Unicode 13-14 smiling face with tear / holding back tears / saluting
			return true
		}
	}
	return false
}

// StripVariationAndZWJ produces a simplified BMP/base-emoji fallback when an
// emoji is not listed explicitly in emojiFallbackTable.
func StripVariationAndZWJ(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r == 0xFE0F {
			continue
		}
		if r == 0x200D {
			// Keep the first base glyph before ZWJ to avoid split sequences
			if b.Len() > 0 {
				break
			}
			continue
		}
		if r >= 0x1F3FB && r <= 0x1F3FF {
			continue
		}
		b.WriteRune(r)
	}
	out := b.String()
	if out == "" {
		return s
	}
	return out
}

// ResolveEmoji resolves an emoji string according to the requested fallback mode,
// guaranteeing a safe non-empty output that avoids tofu boxes on legacy hosts.
func ResolveEmoji(raw, mode string) EmojiResolution {
	m := NormalizeEmojiFallbackMode(mode)
	entry, known := emojiFallbackTable[raw]
	classic := raw
	kaomoji := "(・∀・)"
	text := "[表情]"

	if known {
		classic = entry.Classic
		kaomoji = entry.Kaomoji
		text = entry.TextLabel
	} else if IsModernOrComplexEmoji(raw) {
		stripped := StripVariationAndZWJ(raw)
		// If still in Unicode 12-15 extended block (no older glyph), fall back to safe classic symbol
		first, _ := utf8.DecodeRuneInString(stripped)
		if first >= 0x1FA70 && first <= 0x1FAFF {
			classic = "✨"
		} else if first >= 0x1F972 && first <= 0x1F979 {
			classic = "😊"
		} else {
			classic = stripped
		}
	}

	res := EmojiResolution{
		Original: raw,
		Output:   raw,
		Classic:  classic,
		Kaomoji:  kaomoji,
		Text:     text,
		Mode:     m,
	}

	switch m {
	case EmojiModeAuto:
		// Auto preserves classic emojis and only keeps raw as-is while still supplying fallback metadata
		res.Output = raw
	case EmojiModeClassic:
		if classic != raw {
			res.Output = classic
			res.Degraded = true
			res.Reason = "downgraded_modern_or_zwj_to_classic"
		}
	case EmojiModeKaomoji:
		res.Output = kaomoji
		res.Degraded = kaomoji != raw
		res.Reason = "downgraded_to_kaomoji"
	case EmojiModeText:
		res.Output = text
		res.Degraded = text != raw
		res.Reason = "downgraded_to_text_label"
	}
	return res
}
