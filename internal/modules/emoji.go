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

// EmojiCatalog manages categorized emojis, kaomojis, keyword search, and recent usage.
type EmojiCatalog struct {
	mu          sync.RWMutex
	emojiByWord map[string][]string
	recent      []string
	categories  []EmojiCategory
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
					"(｡･ω･｡)", "ヽ(✿ﾟ▽ﾟ)ノ", "(๑•̀ㅂ•́)و✧", "(≧▽≦)", "(*/ω＼*)",
					"(つ´ω`)つ", "(｡•̀ᴗ-)✧", "(・∀・)", "٩(ˊᗜˋ*)و", "(￣▽￣)ノ",
					"(；′⌒`)", "(╯°□°）╯︵ ┻━┻", "¯\\_(ツ)_/¯", "(¬_¬)", "(o_O)",
					"(づ￣ ³￣)づ", "ヾ(◍°∇°◍)ﾉﾞ", "(ง •̀_•́)ง", "✧*｡٩(ˊᗜˋ*)و✧*｡", "(˘▾˘)~♪",
				},
			},
		},
	}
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

// Search finds emojis matching a Chinese keyword or English tag.
func (ec *EmojiCatalog) Search(query string) []string {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil
	}
	seen := make(map[string]bool)
	var out []string
	add := func(em string) {
		if !seen[em] {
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
