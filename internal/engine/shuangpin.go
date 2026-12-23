package engine

import (
	"strings"

	"jovqo-ime/internal/config"
)

// ShuangpinTable defines a complete Double Pinyin key mapping.
type ShuangpinTable struct {
	ID          config.ShuangpinScheme `json:"id"`
	Name        string                 `json:"name"`
	Description string                 `json:"description"`
	Initials    map[byte]string        `json:"initials"`   // key -> zh/ch/sh
	Finals      map[byte][]string      `json:"finals"`     // key -> candidate finals
	ZeroInitial map[string]string      `json:"zero_init"`  // 2-key combo -> zero-initial syllable (e.g. "aa"->"a", "an"->"an", "ah"->"ang")
}

// GetShuangpinTables returns all 5 built-in Double Pinyin schemes.
func GetShuangpinTables() map[config.ShuangpinScheme]*ShuangpinTable {
	return map[config.ShuangpinScheme]*ShuangpinTable{
		config.SPXiaohe: {
			ID:          config.SPXiaohe,
			Name:        "小鹤双拼",
			Description: "国民级高效率双拼方案，键位均衡无偏手",
			Initials: map[byte]string{
				'v': "zh", 'i': "ch", 'u': "sh",
			},
			Finals: map[byte][]string{
				'q': {"iu"}, 'w': {"ei"}, 'e': {"e"}, 'r': {"uan"}, 't': {"ue", "ve"},
				'y': {"un"}, 'u': {"u"}, 'i': {"i"}, 'o': {"o", "uo"}, 'p': {"ie"},
				'a': {"a"}, 's': {"ong", "iong"}, 'd': {"ai"}, 'f': {"en"}, 'g': {"eng"},
				'h': {"ang"}, 'j': {"an"}, 'k': {"ing", "uai"}, 'l': {"iang", "uang"},
				'z': {"ou"}, 'x': {"ia", "ua"}, 'c': {"ao"}, 'v': {"ui", "v"},
				'b': {"in"}, 'n': {"iao"}, 'm': {"ian"},
			},
			ZeroInitial: map[string]string{
				"aa": "a", "ai": "ai", "an": "an", "ah": "ang", "ao": "ao",
				"ee": "e", "ei": "ei", "en": "en", "eg": "eng", "er": "er",
				"oo": "o", "ou": "ou",
			},
		},
		config.SPZiranma: {
			ID:          config.SPZiranma,
			Name:        "自然码",
			Description: "经典自然码双拼方案，广泛兼容各类输入习惯",
			Initials: map[byte]string{
				'v': "zh", 'i': "ch", 'u': "sh",
			},
			Finals: map[byte][]string{
				'q': {"iu"}, 'w': {"ia", "ua"}, 'e': {"e"}, 'r': {"uan", "er"}, 't': {"ue", "ve"},
				'y': {"uai", "ing"}, 'u': {"u"}, 'i': {"i"}, 'o': {"o", "uo"}, 'p': {"un"},
				'a': {"a"}, 's': {"ong", "iong"}, 'd': {"iang", "uang"}, 'f': {"en"}, 'g': {"eng"},
				'h': {"ang"}, 'j': {"an"}, 'k': {"ao"}, 'l': {"ai"},
				'z': {"ei"}, 'x': {"ie"}, 'c': {"iao"}, 'v': {"ui", "v"},
				'b': {"ou"}, 'n': {"in"}, 'm': {"ian"},
			},
			ZeroInitial: map[string]string{
				"aa": "a", "ai": "ai", "an": "an", "ah": "ang", "ao": "ao",
				"ee": "e", "ei": "ei", "en": "en", "eg": "eng", "er": "er",
				"oo": "o", "ou": "ou",
			},
		},
		config.SPMicrosoft: {
			ID:          config.SPMicrosoft,
			Name:        "微软双拼",
			Description: "Windows 系统原生双拼布局，零迁移成本",
			Initials: map[byte]string{
				'v': "zh", 'i': "ch", 'u': "sh",
			},
			Finals: map[byte][]string{
				'q': {"iu"}, 'w': {"ia", "ua"}, 'e': {"e"}, 'r': {"uan", "er"}, 't': {"ue", "ve"},
				'y': {"uai", "v"}, 'u': {"u"}, 'i': {"i"}, 'o': {"o", "uo"}, 'p': {"un"},
				'a': {"a"}, 's': {"ong", "iong"}, 'd': {"iang", "uang"}, 'f': {"en"}, 'g': {"eng"},
				'h': {"ang"}, 'j': {"an"}, 'k': {"ao"}, 'l': {"ai"},
				'z': {"ei"}, 'x': {"ie"}, 'c': {"iao"}, 'v': {"ui", "ue", "ve"},
				'b': {"ou"}, 'n': {"in"}, 'm': {"ian"}, ';': {"ing"},
			},
			ZeroInitial: map[string]string{
				"oa": "a", "ol": "ai", "oj": "an", "oh": "ang", "ok": "ao",
				"oe": "e", "oz": "ei", "of": "en", "og": "eng", "or": "er",
				"oo": "o", "ob": "ou",
			},
		},
		config.SPSogou: {
			ID:          config.SPSogou,
			Name:        "搜狗双拼",
			Description: "与搜狗/自然码高度一致的常用双拼键位",
			Initials: map[byte]string{
				'v': "zh", 'i': "ch", 'u': "sh",
			},
			Finals: map[byte][]string{
				'q': {"iu"}, 'w': {"ia", "ua"}, 'e': {"e"}, 'r': {"uan", "er"}, 't': {"ue", "ve"},
				'y': {"uai", "v"}, 'u': {"u"}, 'i': {"i"}, 'o': {"o", "uo"}, 'p': {"un"},
				'a': {"a"}, 's': {"ong", "iong"}, 'd': {"iang", "uang"}, 'f': {"en"}, 'g': {"eng"},
				'h': {"ang"}, 'j': {"an"}, 'k': {"ao"}, 'l': {"ai"},
				'z': {"ei"}, 'x': {"ie"}, 'c': {"iao"}, 'v': {"ui", "ue"},
				'b': {"ou"}, 'n': {"in"}, 'm': {"ian"}, ';': {"ing"},
			},
			ZeroInitial: map[string]string{
				"oa": "a", "ol": "ai", "oj": "an", "oh": "ang", "ok": "ao",
				"oe": "e", "oz": "ei", "of": "en", "og": "eng", "or": "er",
				"oo": "o", "ob": "ou",
			},
		},
		config.SPABC: {
			ID:          config.SPABC,
			Name:        "智能ABC双拼",
			Description: "经典智能ABC双拼布局",
			Initials: map[byte]string{
				'a': "zh", 'e': "ch", 'v': "sh",
			},
			Finals: map[byte][]string{
				'q': {"ei"}, 'w': {"ian"}, 'e': {"e"}, 'r': {"iu", "er"}, 't': {"iang", "uang"},
				'y': {"ing"}, 'u': {"u"}, 'i': {"i"}, 'o': {"o", "uo"}, 'p': {"uan"},
				'a': {"a"}, 's': {"ong", "iong"}, 'd': {"ia", "ua"}, 'f': {"en"}, 'g': {"eng"},
				'h': {"ang"}, 'j': {"an"}, 'k': {"ao"}, 'l': {"ai"},
				'z': {"iao"}, 'x': {"ie"}, 'c': {"in", "uai"}, 'v': {"v", "ue", "ve"},
				'b': {"ou"}, 'n': {"un"}, 'm': {"ui", "ue"},
			},
			ZeroInitial: map[string]string{
				"oa": "a", "ol": "ai", "oj": "an", "oh": "ang", "ok": "ao",
				"oe": "e", "oq": "ei", "of": "en", "og": "eng", "or": "er",
				"oo": "o", "ob": "ou",
			},
		},
	}
}

// DecodeShuangpin converts a double-pinyin keystroke sequence into valid full-pinyin syllable sequences.
// For odd trailing keystroke (partial syllable), it appends the initial key as an initial-abbreviation prefix.
func DecodeShuangpin(raw string, scheme config.ShuangpinScheme) ([]string, bool) {
	tables := GetShuangpinTables()
	tbl, ok := tables[scheme]
	if !ok {
		tbl = tables[config.SPXiaohe]
	}
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return nil, false
	}

	var syllables []string
	n := len(s)
	i := 0
	hasPartial := false

	for i < n {
		if s[i] == '\'' {
			i++
			continue
		}
		if i+1 >= n {
			// Single trailing key: treat as initial prefix
			ch := s[i]
			if ini, exists := tbl.Initials[ch]; exists {
				syllables = append(syllables, ini)
			} else {
				syllables = append(syllables, string(ch))
			}
			hasPartial = true
			break
		}

		pair := s[i : i+2]
		if zSyl, exists := tbl.ZeroInitial[pair]; exists {
			syllables = append(syllables, zSyl)
			i += 2
			continue
		}

		initKey := s[i]
		finKey := s[i+1]

		initStr := string(initKey)
		if mapped, exists := tbl.Initials[initKey]; exists {
			initStr = mapped
		}

		finOpts, exists := tbl.Finals[finKey]
		if !exists {
			// Invalid shuangpin pair, fall back to raw letters
			syllables = append(syllables, pair)
			i += 2
			continue
		}

		matched := ""
		for _, fin := range finOpts {
			cand := initStr + fin
			// Normalize v -> u for j/q/x/y
			if (initStr == "j" || initStr == "q" || initStr == "x" || initStr == "y") && strings.HasPrefix(fin, "v") {
				cand = initStr + "u" + fin[1:]
			}
			if ValidSyllables[cand] {
				matched = cand
				break
			}
		}
		if matched == "" {
			// Try normalized ue -> ve for n/l
			for _, fin := range finOpts {
				if (initStr == "n" || initStr == "l") && fin == "ue" && ValidSyllables[initStr+"ve"] {
					matched = initStr + "ve"
					break
				}
				if (initStr == "j" || initStr == "q" || initStr == "x" || initStr == "y") && fin == "ve" && ValidSyllables[initStr+"ue"] {
					matched = initStr + "ue"
					break
				}
			}
		}
		if matched == "" {
			// Fallback to first combination
			matched = initStr + finOpts[0]
		}
		syllables = append(syllables, matched)
		i += 2
	}
	return syllables, hasPartial
}
