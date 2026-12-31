package modules

import (
	"strings"
	"sync"

	"jovqo-ime/internal/data"
)

// EmojiCategory groups emojis or kaomojis for the picker UI.
type EmojiCategory struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Icon  string   `json:"icon"`
	Items []string `json:"items"`
}

// EmojiSearchResult returns primary search hits along with fallback metadata
// so legacy hosts or unmatched queries always receive usable emoji/kaomoji output.
type EmojiSearchResult struct {
	Query        string                 `json:"query"`
	Mode         string                 `json:"mode"`
	Items        []string               `json:"items"`
	Resolutions  []data.EmojiResolution `json:"resolutions"`
	UsedFallback bool                   `json:"used_fallback"`
	FallbackKind string                 `json:"fallback_kind,omitempty"`
}

// EmojiCatalog manages categorized emojis, kaomojis, keyword search, fallback resolution, and recent usage.
type EmojiCatalog struct {
	mu          sync.RWMutex
	emojiByWord map[string][]string
	recent      []string
	categories  []EmojiCategory
}

// Common keyword aliases so English / pinyin / colloquial searches find emojis even if not exact keys.
var emojiAliases = map[string][]string{
	"happy":   {"开心", "笑"},
	"smile":   {"笑", "微笑"},
	"joy":     {"笑哭", "开心"},
	"cry":     {"哭", "泪"},
	"sad":     {"难过", "哭"},
	"love":    {"爱", "心", "喜欢"},
	"heart":   {"心", "爱"},
	"like":    {"赞", "喜欢"},
	"ok":      {"好的", "赞"},
	"thanks":  {"谢谢", "感谢"},
	"fire":    {"火", "热"},
	"cool":    {"酷", "帅"},
	"coffee":  {"咖啡"},
	"shield":  {"盾", "安全"},
	"salute":  {"致敬", "赞"},
	"kaixin":  {"开心"},
	"dianzan": {"赞"},
	"aixin":   {"爱", "心"},
	"xiexie":  {"谢谢", "感谢"},
	"kafei":   {"咖啡"},
	"jiayou":  {"加油", "火"},
}

// NewEmojiCatalog builds the full Emoji & Kaomoji catalog.
func NewEmojiCatalog(ds *data.Dataset) *EmojiCatalog {
	return &EmojiCatalog{
		emojiByWord: ds.EmojiByWord,
		recent:      []string{"😄", "👍", "🔥", "❤️", "✨", "🌲", "👑", "🛡️", "🎉", "☕"},
		categories: []EmojiCategory{
			{
				ID: "smileys", Name: "表情", Icon: "😄",
				Items: []string{
					"😀", "😃", "😄", "😁", "😆", "😅", "🤣", "😂", "🙂", "😉",
					"😊", "😇", "🥰", "😍", "🤩", "😘", "😋", "😜", "🤪", "🤨",
					"🧐", "🤓", "😎", "🥳", "😏", "😌", "😔", "😴", "🤯", "😱",
					"😳", "🥹", "😢", "😭", "😤", "😠", "🤔", "🤭", "🤫", "🫡",
				},
			},
			{
				ID: "gestures", Name: "手势", Icon: "👍",
				Items: []string{
					"👍", "👎", "👌", "✌️", "🤞", "🤟", "🤘", "🤙", "👏", "🙌",
					"🫶", "🤝", "🙏", "💪", "✍️", "👋", "🤚", "🖐️", "✋", "🫡",
					"👆", "👇", "👈", "👉", "☝️", "✊", "👊", "🤜", "🤛", "🎉",
				},
			},
			{
				ID: "nature", Name: "自然松金", Icon: "🌲",
				Items: []string{
					"🌲", "🌳", "🌴", "🌿", "🍀", "🍃", "🎍", "🎋", "🌱", "🪴",
					"✨", "🌟", "⭐", "💫", "☀️", "🌅", "🌙", "🌕", "🌈", "❄️",
					"🔥", "⚡", "💧", "🌊", "🌸", "🌹", "🌺", "🌻", "🌼", "💐",
				},
			},
			{
				ID: "animals", Name: "萌宠", Icon: "🐱",
				Items: []string{
					"🐱", "🐶", "🐼", "🐨", "🦊", "🦁", "🐯", "🐮", "🐷", "🐸",
					"🐵", "🦄", "🐝", "🦋", "🐢", "🐬", "🐳", "🦉", "🦅", "🐉",
				},
			},
			{
				ID: "food", Name: "美食", Icon: "☕",
				Items: []string{
					"☕", "🧋", "🍵", "🥂", "🍻", "🍷", "🍰", "🎂", "🍩", "🍪",
					"🍜", "🍣", "🥟", "🍲", "🍔", "🍕", "🍟", "🌮", "🍉", "🍓",
				},
			},
			{
				ID: "objects", Name: "职场效率", Icon: "💻",
				Items: []string{
					"💻", "🖥️", "⌨️", "📱", "🎙️", "📋", "📝", "📚", "💡", "🔍",
					"🛡️", "🔒", "🔐", "🔑", "👑", "💎", "🏆", "🥇", "🚀", "⚙️",
					"📊", "📈", "💰", "🧧", "📅", "⏰", "✅", "❌", "⚠️", "💯",
				},
			},
			{
				ID: "symbols", Name: "特殊符号", Icon: "★",
				Items: []string{
					"★", "☆", "✦", "✧", "◆", "◇", "●", "○", "■", "□",
					"▲", "△", "→", "←", "↑", "↓", "↔", "⇒", "⇔", "✓",
					"✗", "※", "§", "№", "℃", "℉", "±", "×", "÷", "∞",
					"①", "②", "③", "④", "⑤", "⑥", "⑦", "⑧", "⑨", "⑩",
				},
			},
			{
				ID: "kaomoji", Name: "颜文字", Icon: "(｡･ω･｡)",
				Items: []string{
					"(｡･ω･｡)", "ヽ(✿ﾟ▽ﾟ)ノ", "(๑•̀ㅂ•́)و✧", "(≧▽≦)", "(*/ω\\*)",
					"(つ´ω`)つ", "(｡•̀ᴗ-)✧", "(・∀・)", "٩(ˊᗜˋ*)و", "(￣▽￣)ノ",
					"(；′⌒`)", "(╯°□°）╯︵ ┻━┻", "¯\\_(ツ)_/¯", "(¬_¬)", "(o_O)",
					"(づ￣ ³￣)づ", "ヾ(◍°∇°◍)ﾉﾞ", "(ง •̀_•́)ง", "✧*｡٩(ˊᗜˋ*)و✧*｡", "(˘▾˘)~♪",
				},
			},
		},
	}
}

// Resolve resolves a single emoji according to fallback mode (auto|classic|kaomoji|text).
func (ec *EmojiCatalog) Resolve(em, mode string) data.EmojiResolution {
	return data.ResolveEmoji(em, mode)
}

// Categories returns all emoji categories including the dynamic "最近使用" tab.
func (ec *EmojiCatalog) Categories() []EmojiCategory {
	ec.mu.RLock()
	defer ec.mu.RUnlock()
	out := make([]EmojiCategory, 0, len(ec.categories)+1)
	out = append(out, EmojiCategory{
		ID:    "recent",
		Name:  "最近",
		Icon:  "🕒",
		Items: append([]string(nil), ec.recent...),
	})
	out = append(out, ec.categories...)
	return out
}

// CategoriesForMode returns all categories with items downgraded according to fallback mode
// (deduplicated within each category while preserving order).
func (ec *EmojiCatalog) CategoriesForMode(mode string) []EmojiCategory {
	m := data.NormalizeEmojiFallbackMode(mode)
	base := ec.Categories()
	if m == data.EmojiModeAuto {
		return base
	}
	out := make([]EmojiCategory, 0, len(base))
	for _, cat := range base {
		if cat.ID == "kaomoji" || cat.ID == "symbols" {
			out = append(out, cat)
			continue
		}
		seen := make(map[string]bool, len(cat.Items))
		items := make([]string, 0, len(cat.Items))
		for _, raw := range cat.Items {
			resolved := data.ResolveEmoji(raw, m).Output
			if resolved != "" && !seen[resolved] {
				seen[resolved] = true
				items = append(items, resolved)
			}
		}
		icon := data.ResolveEmoji(cat.Icon, m).Output
		out = append(out, EmojiCategory{
			ID:    cat.ID,
			Name:  cat.Name,
			Icon:  icon,
			Items: items,
		})
	}
	return out
}

// Search finds emojis matching a Chinese keyword or English tag.
func (ec *EmojiCatalog) Search(query string) []string {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil
	}
	seen := make(map[string]bool)
	var out []string
	add := func(em string) {
		if em != "" && !seen[em] {
			seen[em] = true
			out = append(out, em)
		}
	}
	if exact, ok := ec.emojiByWord[q]; ok {
		for _, em := range exact {
			add(em)
		}
	}
	for word, ems := range ec.emojiByWord {
		if strings.Contains(strings.ToLower(word), q) {
			for _, em := range ems {
				add(em)
				if len(out) >= 36 {
					return out
				}
			}
		}
	}
	return out
}

// SearchWithFallback searches emojis by keyword, falling back to alias/pinyin expansion
// and finally curated kaomoji suggestions when direct lookup yields nothing, then applies
// the requested compatibility fallback mode (auto|classic|kaomoji|text).
func (ec *EmojiCatalog) SearchWithFallback(query, mode string) EmojiSearchResult {
	m := data.NormalizeEmojiFallbackMode(mode)
	q := strings.ToLower(strings.TrimSpace(query))
	res := EmojiSearchResult{Query: query, Mode: m}
	if q == "" {
		return res
	}

	rawHits := ec.Search(q)
	if len(rawHits) == 0 {
		// Alias / pinyin fallback expansion
		if aliases, ok := emojiAliases[q]; ok {
			seen := map[string]bool{}
			for _, al := range aliases {
				for _, em := range ec.Search(al) {
					if !seen[em] {
						seen[em] = true
						rawHits = append(rawHits, em)
					}
				}
			}
			if len(rawHits) > 0 {
				res.UsedFallback = true
				res.FallbackKind = "alias_expansion"
			}
		}
	}
	if len(rawHits) == 0 {
		// Final graceful fallback: universal kaomoji set (never empty/tofu)
		res.UsedFallback = true
		res.FallbackKind = "kaomoji_fallback"
		fallbackKaomojis := []string{"(・∀・)", "(≧▽≦)", "(｡･ω･｡)", "(๑•̀ㅂ•́)و✧", "¯\\_(ツ)_/¯", "(￣▽￣)ノ"}
		for _, k := range fallbackKaomojis {
			res.Items = append(res.Items, k)
			res.Resolutions = append(res.Resolutions, data.EmojiResolution{
				Original: k,
				Output:   k,
				Classic:  k,
				Kaomoji:  k,
				Text:     k,
				Mode:     m,
				Degraded: true,
				Reason:   "no_exact_emoji_fallback_kaomoji",
			})
		}
		return res
	}

	seenOut := map[string]bool{}
	for _, raw := range rawHits {
		r := data.ResolveEmoji(raw, m)
		if r.Degraded {
			res.UsedFallback = true
			if res.FallbackKind == "" {
				res.FallbackKind = r.Reason
			}
		}
		if !seenOut[r.Output] {
			seenOut[r.Output] = true
			res.Items = append(res.Items, r.Output)
			res.Resolutions = append(res.Resolutions, r)
		}
	}
	return res
}

// RecordUse puts a selected emoji at the front of the recent list.
func (ec *EmojiCatalog) RecordUse(em string) {
	if em == "" {
		return
	}
	ec.mu.Lock()
	defer ec.mu.Unlock()
	next := []string{em}
	for _, old := range ec.recent {
		if old != em {
			next = append(next, old)
		}
		if len(next) >= 24 {
			break
		}
	}
	ec.recent = next
}
