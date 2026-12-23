package engine

import (
	"strings"

	"jovqo-ime/internal/config"
)

// ValidSyllables contains all standard Mandarin Pinyin syllables (including v for ü).
var ValidSyllables = map[string]bool{
	"a": true, "ai": true, "an": true, "ang": true, "ao": true,
	"ba": true, "bai": true, "ban": true, "bang": true, "bao": true, "bei": true, "ben": true, "beng": true, "bi": true, "bian": true, "biao": true, "bie": true, "bin": true, "bing": true, "bo": true, "bu": true,
	"ca": true, "cai": true, "can": true, "cang": true, "cao": true, "ce": true, "cen": true, "ceng": true, "cha": true, "chai": true, "chan": true, "chang": true, "chao": true, "che": true, "chen": true, "cheng": true, "chi": true, "chong": true, "chou": true, "chu": true, "chua": true, "chuai": true, "chuan": true, "chuang": true, "chui": true, "chun": true, "chuo": true, "ci": true, "cong": true, "cou": true, "cu": true, "cuan": true, "cui": true, "cun": true, "cuo": true,
	"da": true, "dai": true, "dan": true, "dang": true, "dao": true, "de": true, "dei": true, "den": true, "deng": true, "di": true, "dia": true, "dian": true, "diao": true, "die": true, "ding": true, "diu": true, "dong": true, "dou": true, "du": true, "duan": true, "dui": true, "dun": true, "duo": true,
	"e": true, "ei": true, "en": true, "eng": true, "er": true,
	"fa": true, "fan": true, "fang": true, "fei": true, "fen": true, "feng": true, "fo": true, "fou": true, "fu": true,
	"ga": true, "gai": true, "gan": true, "gang": true, "gao": true, "ge": true, "gei": true, "gen": true, "geng": true, "gong": true, "gou": true, "gu": true, "gua": true, "guai": true, "guan": true, "guang": true, "gui": true, "gun": true, "guo": true,
	"ha": true, "hai": true, "han": true, "hang": true, "hao": true, "he": true, "hei": true, "hen": true, "heng": true, "hong": true, "hou": true, "hu": true, "hua": true, "huai": true, "huan": true, "huang": true, "hui": true, "hun": true, "huo": true,
	"ji": true, "jia": true, "jian": true, "jiang": true, "jiao": true, "jie": true, "jin": true, "jing": true, "jiong": true, "jiu": true, "ju": true, "juan": true, "jue": true, "jun": true,
	"ka": true, "kai": true, "kan": true, "kang": true, "kao": true, "ke": true, "kei": true, "ken": true, "keng": true, "kong": true, "kou": true, "ku": true, "kua": true, "kuai": true, "kuan": true, "kuang": true, "kui": true, "kun": true, "kuo": true,
	"la": true, "lai": true, "lan": true, "lang": true, "lao": true, "le": true, "lei": true, "leng": true, "li": true, "lia": true, "lian": true, "liang": true, "liao": true, "lie": true, "lin": true, "ling": true, "liu": true, "lo": true, "long": true, "lou": true, "lu": true, "luan": true, "lue": true, "lun": true, "luo": true, "lv": true, "lve": true,
	"ma": true, "mai": true, "man": true, "mang": true, "mao": true, "me": true, "mei": true, "men": true, "meng": true, "mi": true, "mian": true, "miao": true, "mie": true, "min": true, "ming": true, "miu": true, "mo": true, "mou": true, "mu": true,
	"na": true, "nai": true, "nan": true, "nang": true, "nao": true, "ne": true, "nei": true, "nen": true, "neng": true, "ni": true, "nian": true, "niang": true, "niao": true, "nie": true, "nin": true, "ning": true, "niu": true, "nong": true, "nou": true, "nu": true, "nuan": true, "nue": true, "nun": true, "nuo": true, "nv": true, "nve": true,
	"o": true, "ou": true,
	"pa": true, "pai": true, "pan": true, "pang": true, "pao": true, "pei": true, "pen": true, "peng": true, "pi": true, "pian": true, "piao": true, "pie": true, "pin": true, "ping": true, "po": true, "pou": true, "pu": true,
	"qi": true, "qia": true, "qian": true, "qiang": true, "qiao": true, "qie": true, "qin": true, "qing": true, "qiong": true, "qiu": true, "qu": true, "quan": true, "que": true, "qun": true,
	"ran": true, "rang": true, "rao": true, "re": true, "ren": true, "reng": true, "ri": true, "rong": true, "rou": true, "ru": true, "rua": true, "ruan": true, "rui": true, "run": true, "ruo": true,
	"sa": true, "sai": true, "san": true, "sang": true, "sao": true, "se": true, "sen": true, "seng": true, "sha": true, "shai": true, "shan": true, "shang": true, "shao": true, "she": true, "shei": true, "shen": true, "sheng": true, "shi": true, "shou": true, "shu": true, "shua": true, "shuai": true, "shuan": true, "shuang": true, "shui": true, "shun": true, "shuo": true, "si": true, "song": true, "sou": true, "su": true, "suan": true, "sui": true, "sun": true, "suo": true,
	"ta": true, "tai": true, "tan": true, "tang": true, "tao": true, "te": true, "teng": true, "ti": true, "tian": true, "tiao": true, "tie": true, "ting": true, "tong": true, "tou": true, "tu": true, "tuan": true, "tui": true, "tun": true, "tuo": true,
	"wa": true, "wai": true, "wan": true, "wang": true, "wei": true, "wen": true, "weng": true, "wo": true, "wu": true,
	"xi": true, "xia": true, "xian": true, "xiang": true, "xiao": true, "xie": true, "xin": true, "xing": true, "xiong": true, "xiu": true, "xu": true, "xuan": true, "xue": true, "xun": true,
	"ya": true, "yan": true, "yang": true, "yao": true, "ye": true, "yi": true, "yin": true, "ying": true, "yo": true, "yong": true, "you": true, "yu": true, "yuan": true, "yue": true, "yun": true,
	"za": true, "zai": true, "zan": true, "zang": true, "zao": true, "ze": true, "zei": true, "zen": true, "zeng": true, "zha": true, "zhai": true, "zhan": true, "zhang": true, "zhao": true, "zhe": true, "zhei": true, "zhen": true, "zheng": true, "zhi": true, "zhong": true, "zhou": true, "zhu": true, "zhua": true, "zhuai": true, "zhuan": true, "zhuang": true, "zhui": true, "zhun": true, "zhuo": true, "zi": true, "zong": true, "zou": true, "zu": true, "zuan": true, "zui": true, "zun": true, "zuo": true,
}

// ValidInitials are valid Mandarin initials (used for Jianpin / abbreviated pinyin).
var ValidInitials = map[string]bool{
	"b": true, "p": true, "m": true, "f": true,
	"d": true, "t": true, "n": true, "l": true,
	"g": true, "k": true, "h": true,
	"j": true, "q": true, "x": true,
	"zh": true, "ch": true, "sh": true, "r": true,
	"z": true, "c": true, "s": true,
	"y": true, "w": true,
}

// ValidSyllablePrefixes is precomputed for prefix matching while typing partial syllables.
var ValidSyllablePrefixes map[string]bool

// QWERTY neighbor keys for smart typo correction.
var qwertyNeighbors = map[byte]string{
	'q': "wa", 'w': "qeas", 'e': "wrsd", 'r': "etdf", 't': "ryfg", 'y': "tugh", 'u': "yihj", 'i': "uojk", 'o': "ipkl", 'p': "ol",
	'a': "qwsz", 's': "awedxz", 'd': "serfcx", 'f': "drtgvc", 'g': "ftyhbv", 'h': "gyujnb", 'j': "huikmn", 'k': "jiolm", 'l': "kop",
	'z': "asx", 'x': "zsdc", 'c': "xdfv", 'v': "cfgb", 'b': "vghn", 'n': "bhjm", 'm': "njk",
}

func init() {
	ValidSyllablePrefixes = make(map[string]bool, 1500)
	for syl := range ValidSyllables {
		for i := 1; i <= len(syl); i++ {
			ValidSyllablePrefixes[syl[:i]] = true
		}
	}
}

// SyllableToken represents one parsed piece of user Pinyin input.
type SyllableToken struct {
	Text      string
	IsFull    bool // Complete valid syllable
	IsInitial bool // Valid initial abbreviation (e.g., "b" in "bj")
	IsPartial bool // Partial prefix of a syllable (e.g., "zhon" while typing "zhong")
}

// SegmentPinyin splits continuous raw pinyin (possibly with `'`) into the best sequence of syllables.
// Uses dynamic programming favoring complete syllables, fewer tokens, and preferring valid splits like xi'an or zhongguo.
func SegmentPinyin(raw string) []SyllableToken {
	raw = strings.ToLower(strings.TrimSpace(raw))
	if raw == "" {
		return nil
	}

	// Handle explicit apostrophe separators first.
	if strings.Contains(raw, "'") {
		parts := strings.Split(raw, "'")
		var all []SyllableToken
		for _, p := range parts {
			if p == "" {
				continue
			}
			all = append(all, segmentContinuous(p)...)
		}
		return all
	}
	return segmentContinuous(raw)
}

func segmentContinuous(s string) []SyllableToken {
	n := len(s)
	if n == 0 {
		return nil
	}

	type dpNode struct {
		score int // higher is better
		prev  int
		tok   SyllableToken
	}

	const negInf = -1 << 29
	dp := make([]dpNode, n+1)
	for i := 1; i <= n; i++ {
		dp[i].score = negInf
	}
	dp[0].score = 0

	for i := 0; i < n; i++ {
		if dp[i].score <= negInf/2 {
			continue
		}
		maxLen := 6
		if i+maxLen > n {
			maxLen = n - i
		}
		for l := 1; l <= maxLen; l++ {
			sub := s[i : i+l]
			next := i + l
			var tok SyllableToken
			var gain int

			if ValidSyllables[sub] {
				tok = SyllableToken{Text: sub, IsFull: true}
				// Strongly reward longer full syllables; mild penalty per token to avoid over-splitting (e.g. "xi"+"an" vs "xian" unless apostrophe)
				gain = 100*l - 18
				// Special disambiguation: avoid leaving an orphaned consonant like "g" after "zhan"+"g" -> prefer "zhang"
				if next < n && (s[next] == 'g' || s[next] == 'n') && l < maxLen && ValidSyllables[s[i:next+1]] {
					gain -= 12
				}
			} else if ValidInitials[sub] {
				tok = SyllableToken{Text: sub, IsInitial: true}
				gain = 22*l - 35
			} else if next == n && ValidSyllablePrefixes[sub] {
				// Trailing unfinished syllable currently being typed
				tok = SyllableToken{Text: sub, IsPartial: true}
				gain = 40*l - 25
			} else {
				// Unknown chunk (could be typo or English) - allow single char fallback with strong penalty
				if l == 1 {
					tok = SyllableToken{Text: sub}
					gain = -60
				} else {
					continue
				}
			}

			candScore := dp[i].score + gain
			if candScore > dp[next].score {
				dp[next] = dpNode{score: candScore, prev: i, tok: tok}
			}
		}
	}

	var res []SyllableToken
	for cur := n; cur > 0; {
		node := dp[cur]
		res = append(res, node.tok)
		cur = node.prev
	}
	// Reverse
	for l, r := 0, len(res)-1; l < r; l, r = l+1, r-1 {
		res[l], res[r] = res[r], res[l]
	}
	return res
}

// ExpandFuzzySyllable returns the original syllable plus all enabled fuzzy-pinyin variants.
func ExpandFuzzySyllable(syl string, fz config.FuzzyConfig) []string {
	if !fz.Enabled || syl == "" {
		return []string{syl}
	}

	set := map[string]bool{syl: true}
	add := func(s string) {
		if ValidSyllables[s] || ValidInitials[s] {
			set[s] = true
		}
	}

	// Step 1: Initial fuzzy transforms
	initVariants := []string{syl}
	tryInitSwap := func(a, b string) {
		for _, cur := range append([]string(nil), initVariants...) {
			if strings.HasPrefix(cur, a) && (a != "z" || !strings.HasPrefix(cur, "zh")) &&
				(a != "c" || !strings.HasPrefix(cur, "ch")) &&
				(a != "s" || !strings.HasPrefix(cur, "sh")) {
				cand := b + cur[len(a):]
				if ValidSyllables[cand] || ValidInitials[cand] {
					initVariants = append(initVariants, cand)
					add(cand)
				}
			}
			if strings.HasPrefix(cur, b) {
				cand := a + cur[len(b):]
				if ValidSyllables[cand] || ValidInitials[cand] {
					initVariants = append(initVariants, cand)
					add(cand)
				}
			}
		}
	}

	if fz.ZZh {
		tryInitSwap("z", "zh")
	}
	if fz.CCh {
		tryInitSwap("c", "ch")
	}
	if fz.SSh {
		tryInitSwap("s", "sh")
	}
	if fz.LN {
		tryInitSwap("l", "n")
	}
	if fz.FH {
		tryInitSwap("f", "h")
	}
	if fz.RL {
		tryInitSwap("r", "l")
	}
	if fz.KG {
		tryInitSwap("k", "g")
	}

	// Step 2: Final fuzzy transforms applied across all initial variants
	tryFinalSwap := func(a, b string) {
		for _, cur := range initVariants {
			if strings.HasSuffix(cur, a) && !strings.HasSuffix(cur, b) {
				add(cur[:len(cur)-len(a)] + b)
			}
			if strings.HasSuffix(cur, b) {
				add(cur[:len(cur)-len(b)] + a)
			}
		}
	}

	if fz.AnAng {
		tryFinalSwap("an", "ang")
	}
	if fz.EnEng {
		tryFinalSwap("en", "eng")
	}
	if fz.InIng {
		tryFinalSwap("in", "ing")
	}
	if fz.IanIang {
		tryFinalSwap("ian", "iang")
	}
	if fz.UanUang {
		tryFinalSwap("uan", "uang")
	}

	out := make([]string, 0, len(set))
	out = append(out, syl) // Keep original first
	for k := range set {
		if k != syl {
			out = append(out, k)
		}
	}
	return out
}

// CorrectPinyinTypos generates plausible corrected pinyin strings for common typing mistakes:
// 1. Adjacent character transpositions (e.g., "nihoa" -> "nihao", "zhonggou" -> "zhongguo", "pignyin" -> "pinyin")
// 2. Accidental repeated letters (e.g., "nihaoo" -> "nihao", "shuruffa" -> "shurufa")
// 3. Common vowel/final slips ("gn" -> "ng", "ou" <-> "uo", "iu" <-> "ui", "ie" <-> "ei")
// 4. Single QWERTY neighbor-key typo when segmentation has invalid chunks (e.g., "nihap" -> "nihao")
func CorrectPinyinTypos(raw string) []string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if len(s) < 3 || len(s) > 28 {
		return nil
	}

	seen := map[string]bool{s: true}
	var results []string

	isGoodPinyin := func(cand string) bool {
		toks := SegmentPinyin(cand)
		if len(toks) == 0 {
			return false
		}
		bad := 0
		for _, t := range toks {
			if !t.IsFull && !t.IsPartial {
				bad++
			}
		}
		return bad == 0
	}

	addIfValid := func(cand string) {
		if cand == "" || seen[cand] {
			return
		}
		seen[cand] = true
		if isGoodPinyin(cand) {
			results = append(results, cand)
		}
	}

	// 1. Common substring fixes: "gn" -> "ng", "mg" -> "ng", "ue" typo
	if strings.Contains(s, "gn") {
		addIfValid(strings.ReplaceAll(s, "gn", "ng"))
	}

	// 2. Deduplicate accidental double consonants/vowels (keep valid double 'a'/'e'/'o' only when needed)
	var dedup strings.Builder
	for i := 0; i < len(s); i++ {
		if i > 0 && s[i] == s[i-1] {
			continue
		}
		dedup.WriteByte(s[i])
	}
	if dedup.Len() != len(s) {
		addIfValid(dedup.String())
	}

	// 3. Single adjacent character transpositions
	b := []byte(s)
	for i := 0; i+1 < len(b); i++ {
		if b[i] == b[i+1] {
			continue
		}
		b[i], b[i+1] = b[i+1], b[i]
		addIfValid(string(b))
		b[i], b[i+1] = b[i+1], b[i]
		if len(results) >= 6 {
			return results
		}
	}

	// 4. Single missing letter insertion for common dropped vowels/n/g (e.g., "beijng" -> "beijing")
	if len(results) < 4 {
		inserts := []byte{'i', 'u', 'a', 'e', 'o', 'n', 'g'}
		for i := 1; i < len(s); i++ {
			for _, ch := range inserts {
				cand := s[:i] + string(ch) + s[i:]
				if !seen[cand] {
					seen[cand] = true
					toks := SegmentPinyin(cand)
					allFull := len(toks) > 0
					for _, t := range toks {
						if !t.IsFull {
							allFull = false
							break
						}
					}
					if allFull {
						results = append(results, cand)
						if len(results) >= 6 {
							return results
						}
					}
				}
			}
		}
	}

	// 5. QWERTY neighbor substitution when current segmentation has an invalid/unmatched token
	if len(results) < 4 {
		toks := SegmentPinyin(s)
		hasBad := false
		for _, t := range toks {
			if !t.IsFull {
				hasBad = true
				break
			}
		}
		if hasBad {
			for i := 0; i < len(b); i++ {
				nbrs := qwertyNeighbors[b[i]]
				orig := b[i]
				for j := 0; j < len(nbrs); j++ {
					b[i] = nbrs[j]
					cand := string(b)
					if !seen[cand] {
						seen[cand] = true
						ctoks := SegmentPinyin(cand)
						allFull := len(ctoks) > 0
						for _, t := range ctoks {
							if !t.IsFull {
								allFull = false
								break
							}
						}
						if allFull {
							results = append(results, cand)
							if len(results) >= 6 {
								b[i] = orig
								return results
							}
						}
					}
				}
				b[i] = orig
			}
		}
	}

	return results
}
