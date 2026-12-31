package engine

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"jovqo-ime/internal/config"
	"jovqo-ime/internal/data"
)

// Candidate represents one selectable item in the IME candidate bar.
type Candidate struct {
	Text       string `json:"text"`
	Hint       string `json:"hint,omitempty"`       // Pinyin / Wubi / corrected spelling hint
	Source     string `json:"source"`               // pinyin | sentence | shuangpin | wubi | english | phrase | emoji | cloud | fuzzy | typo | assoc | user
	Badge      string `json:"badge,omitempty"`      // Optional UI tag: 短语 / 表情 / 云词 / 纠错 / 模糊 / 英文 / 五笔 / 联想
	Score      int    `json:"score"`
	Code       string `json:"code,omitempty"`       // Matched code for learning
	ConsumeLen int    `json:"consume_len,omitempty"`// How many raw chars consumed (0 = all)
}

// QueryResult is the complete evaluation result for a raw keystroke buffer.
type QueryResult struct {
	Raw          string      `json:"raw"`
	DisplayCode  string      `json:"display_code"` // Formatted preedit e.g. "ni'hao" or "zhong'guo"
	Mode         string      `json:"mode"`
	Candidates   []Candidate `json:"candidates"`
	CorrectedTo  string      `json:"corrected_to,omitempty"`
	CloudPending bool        `json:"cloud_pending,omitempty"`
	LatencyUs    int64       `json:"latency_us"`
}

// UserDictData stores user-learned word frequencies and bigrams for persistence & sync.
type UserDictData struct {
	UpdatedAt   string                    `json:"updated_at"`
	WordFreq    map[string]int            `json:"word_freq"`    // key = code + "\t" + word -> frequency boost
	Bigrams     map[string]map[string]int `json:"bigrams"`      // prev -> next -> count
	CustomWords []data.DictEntry          `json:"custom_words"` // User-imported words
}

type wordEntry struct {
	word   string
	code   string
	weight int
	source string
}

// CloudQuerier is an optional hook for asynchronous/online cloud candidate lookup.
type CloudQuerier interface {
	QueryOnline(pinyin string, cfg config.Config) []Candidate
}

// Engine is the core JOVQO Chinese IME engine.
type Engine struct {
	mu           sync.RWMutex
	ds           *data.Dataset
	dataDir      string
	userDictPath string
	userDict     UserDictData

	// Fast lookup indices
	pyExact      map[string][]wordEntry // "ni hao" -> entries
	pyInitials   map[string][]wordEntry // "nh" -> entries
	pySingle     map[string][]wordEntry // "ni" -> single char entries
	pyByPrefix   map[string][]string    // prefix (1..4) -> sorted valid syllables
	wubi86       map[string][]wordEntry
	wubi86Keys   []string
	wubi98       map[string][]wordEntry
	wubi98Keys   []string
	englishExact map[string][]wordEntry
	englishPref  map[string][]wordEntry // 2-char prefix bucket
	cloudIndex   map[string]map[string][]wordEntry // packID -> pyCode -> entries

	cloudQuerier CloudQuerier
	hotwords     []data.DictEntry

	// Quote pairing state
	doubleQuoteOpen bool
	singleQuoteOpen bool
}

// NewEngine loads all embedded dictionaries and builds in-memory indices.
func NewEngine(ds *data.Dataset, dataDir string) (*Engine, error) {
	e := &Engine{
		ds:           ds,
		dataDir:      dataDir,
		userDictPath: filepath.Join(dataDir, "user_dict.json"),
		userDict: UserDictData{
			WordFreq: make(map[string]int),
			Bigrams:  make(map[string]map[string]int),
		},
		pyExact:      make(map[string][]wordEntry, 45000),
		pyInitials:   make(map[string][]wordEntry, 22000),
		pySingle:     make(map[string][]wordEntry, 500),
		pyByPrefix:   make(map[string][]string, 1500),
		wubi86:       make(map[string][]wordEntry, 38000),
		wubi98:       make(map[string][]wordEntry, 36000),
		englishExact: make(map[string][]wordEntry, 15000),
		englishPref:  make(map[string][]wordEntry, 700),
		cloudIndex:   make(map[string]map[string][]wordEntry, 6),
	}

	e.buildIndices()
	_ = e.loadUserDict()
	return e, nil
}

// SetCloudQuerier attaches an optional online cloud candidate provider.
func (e *Engine) SetCloudQuerier(cq CloudQuerier) {
	e.mu.Lock()
	e.cloudQuerier = cq
	e.mu.Unlock()
}

// AddPinyinEntries merges downloaded hotword entries into indices (user dict untouched).
func (e *Engine) AddPinyinEntries(entries []data.DictEntry) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	added := 0
	for _, it := range entries {
		if it.Word == "" || it.Code == "" {
			continue
		}
		e.hotwords = append(e.hotwords, it)
		we := wordEntry{word: it.Word, code: it.Code, weight: it.Weight, source: "hotword"}
		e.pyExact[it.Code] = append(e.pyExact[it.Code], we)
		if inits := extractInitials(it.Code); len(inits) >= 2 && len(inits) <= 6 && len(e.pyInitials[inits]) < 24 {
			e.pyInitials[inits] = append(e.pyInitials[inits], we)
		}
		added++
	}
	if added > 0 {
		sortEntryMap(e.pyExact)
		sortEntryMap(e.pyInitials)
	}
	return added
}

// ReplaceHotwords atomically replaces the active hotword layer and rebuilds
// pinyin indices from the immutable built-in dataset plus entries (nil clears
// all hotwords back to the pure built-in dictionary). User-learned frequencies
// and custom words in user_dict.json are never modified.
func (e *Engine) ReplaceHotwords(entries []data.DictEntry) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	clean := make([]data.DictEntry, 0, len(entries))
	for _, it := range entries {
		if it.Word == "" || it.Code == "" {
			continue
		}
		clean = append(clean, it)
	}
	e.hotwords = clean
	e.rebuildPinyinIndicesLocked()
	return len(clean)
}

// ActiveHotwordCount returns the number of currently active hotword entries.
func (e *Engine) ActiveHotwordCount() int {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return len(e.hotwords)
}

func (e *Engine) rebuildPinyinIndicesLocked() {
	e.pyExact = make(map[string][]wordEntry, len(e.ds.PinyinEntries)+len(e.hotwords))
	e.pyInitials = make(map[string][]wordEntry, 22000)
	e.pySingle = make(map[string][]wordEntry, 500)

	for _, it := range e.ds.PinyinEntries {
		we := wordEntry{word: it.Word, code: it.Code, weight: it.Weight, source: "pinyin"}
		e.pyExact[it.Code] = append(e.pyExact[it.Code], we)
		if utf8.RuneCountInString(it.Word) == 1 && !strings.Contains(it.Code, " ") {
			e.pySingle[it.Code] = append(e.pySingle[it.Code], we)
		} else if strings.Contains(it.Code, " ") {
			inits := extractInitials(it.Code)
			if len(inits) >= 2 && len(inits) <= 6 && len(e.pyInitials[inits]) < 24 {
				e.pyInitials[inits] = append(e.pyInitials[inits], we)
			}
		}
	}
	for _, it := range e.hotwords {
		we := wordEntry{word: it.Word, code: it.Code, weight: it.Weight, source: "hotword"}
		e.pyExact[it.Code] = append(e.pyExact[it.Code], we)
		if inits := extractInitials(it.Code); len(inits) >= 2 && len(inits) <= 6 && len(e.pyInitials[inits]) < 24 {
			e.pyInitials[inits] = append(e.pyInitials[inits], we)
		}
	}
	sortEntryMap(e.pyExact)
	sortEntryMap(e.pySingle)
	sortEntryMap(e.pyInitials)
}

// Dataset returns the underlying embedded dataset (for handwriting/emoji/cloud modules).
func (e *Engine) Dataset() *data.Dataset {
	return e.ds
}

func (e *Engine) buildIndices() {
	// 1. Syllable prefix table
	for syl := range ValidSyllables {
		for l := 1; l <= len(syl) && l <= 5; l++ {
			pref := syl[:l]
			e.pyByPrefix[pref] = append(e.pyByPrefix[pref], syl)
		}
	}
	for k := range e.pyByPrefix {
		sort.Strings(e.pyByPrefix[k])
	}

	// 2. Pinyin exact, single, and initial-abbreviation indices
	e.rebuildPinyinIndicesLocked()

	// 3. Wubi 86 & 98
	w86Set := make(map[string]bool, 38000)
	for _, it := range e.ds.Wubi86Entries {
		e.wubi86[it.Code] = append(e.wubi86[it.Code], wordEntry{
			word: it.Word, code: it.Code, weight: it.Weight, source: "wubi",
		})
		if !w86Set[it.Code] {
			w86Set[it.Code] = true
			e.wubi86Keys = append(e.wubi86Keys, it.Code)
		}
	}
	sort.Strings(e.wubi86Keys)
	sortEntryMap(e.wubi86)

	w98Set := make(map[string]bool, 36000)
	for _, it := range e.ds.Wubi98Entries {
		e.wubi98[it.Code] = append(e.wubi98[it.Code], wordEntry{
			word: it.Word, code: it.Code, weight: it.Weight, source: "wubi",
		})
		if !w98Set[it.Code] {
			w98Set[it.Code] = true
			e.wubi98Keys = append(e.wubi98Keys, it.Code)
		}
	}
	sort.Strings(e.wubi98Keys)
	sortEntryMap(e.wubi98)

	// 4. English index
	for _, it := range e.ds.EnglishWords {
		we := wordEntry{word: it.Word, code: it.Code, weight: it.Weight, source: "english"}
		e.englishExact[it.Code] = append(e.englishExact[it.Code], we)
		if len(it.Code) >= 2 {
			p2 := it.Code[:2]
			e.englishPref[p2] = append(e.englishPref[p2], we)
		}
	}
	sortEntryMap(e.englishExact)
	sortEntryMap(e.englishPref)

	// 5. Cloud packs index
	for id, pack := range e.ds.CloudPacks {
		idx := make(map[string][]wordEntry, len(pack.Parsed))
		for _, it := range pack.Parsed {
			we := wordEntry{word: it.Word, code: it.Code, weight: it.Weight, source: "cloud"}
			idx[it.Code] = append(idx[it.Code], we)
			inits := extractInitials(it.Code)
			if len(inits) >= 2 {
				idx["init:"+inits] = append(idx["init:"+inits], we)
			}
		}
		e.cloudIndex[id] = idx
	}
}

func sortEntryMap(m map[string][]wordEntry) {
	for k := range m {
		list := m[k]
		sort.Slice(list, func(i, j int) bool {
			if list[i].weight != list[j].weight {
				return list[i].weight > list[j].weight
			}
			return list[i].word < list[j].word
		})
	}
}

func extractInitials(pyCode string) string {
	parts := strings.Split(pyCode, " ")
	var b strings.Builder
	b.Grow(len(parts))
	for _, p := range parts {
		if len(p) > 0 {
			b.WriteByte(p[0])
		}
	}
	return b.String()
}

// Query computes ranked IME candidates for the current raw composition string.
func (e *Engine) Query(raw string, cfg config.Config) QueryResult {
	start := time.Now()
	res := QueryResult{
		Raw:         raw,
		DisplayCode: raw,
		Mode:        string(cfg.InputMode),
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return res
	}

	e.mu.RLock()
	defer e.mu.RUnlock()

	lower := strings.ToLower(trimmed)
	var cands []Candidate
	seen := make(map[string]bool, 32)
	addCand := func(c Candidate) {
		if c.Text == "" || seen[c.Text] {
			return
		}
		seen[c.Text] = true
		cands = append(cands, c)
	}

	// 1. Quick Phrases (highest priority when exact trigger matches)
	if cfg.QuickPhraseEnable {
		for _, qp := range cfg.QuickPhrases {
			if !qp.Enabled || qp.Trigger == "" {
				continue
			}
			if strings.EqualFold(qp.Trigger, lower) {
				expanded := ExpandMacro(qp.Content)
				addCand(Candidate{
					Text:   expanded,
					Hint:   qp.Category,
					Source: "phrase",
					Badge:  "短语",
					Score:  1_000_000,
					Code:   lower,
				})
			}
		}
	}

	// 2. Direct English / Uppercase / Brand Mixed Input handling
	hasUpper := false
	hasDigit := false
	for _, r := range trimmed {
		if unicode.IsUpper(r) {
			hasUpper = true
		}
		if unicode.IsDigit(r) {
			hasDigit = true
		}
	}

	// If user explicitly types uppercase (e.g. "JOVQO", "VSCode", "API"), prioritize exact English token
	if cfg.MixedEnglish && (hasUpper || hasDigit) {
		addCand(Candidate{
			Text:   trimmed,
			Hint:   "英文直出",
			Source: "english",
			Badge:  "英文",
			Score:  950_000,
			Code:   lower,
		})
	}

	// 3. Dispatch by InputMode
	switch cfg.InputMode {
	case config.ModeWubi86:
		wbCands, disp := e.queryWubi(lower, e.wubi86, e.wubi86Keys, cfg, false)
		res.DisplayCode = disp
		for _, c := range wbCands {
			addCand(c)
		}
	case config.ModeWubi98:
		wbCands, disp := e.queryWubi(lower, e.wubi98, e.wubi98Keys, cfg, false)
		res.DisplayCode = disp
		for _, c := range wbCands {
			addCand(c)
		}
	case config.ModeWubiPinyin:
		wbCands, _ := e.queryWubi(lower, e.wubi86, e.wubi86Keys, cfg, true)
		for _, c := range wbCands {
			addCand(c)
		}
		pyCands, disp, corr := e.queryPinyinCore(lower, cfg, false)
		res.DisplayCode = disp
		res.CorrectedTo = corr
		for _, c := range pyCands {
			addCand(c)
		}
	case config.ModeShuangpin:
		spCands, disp := e.queryShuangpin(lower, cfg)
		res.DisplayCode = disp
		for _, c := range spCands {
			addCand(c)
		}
	default: // ModePinyin
		pyCands, disp, corr := e.queryPinyinCore(lower, cfg, false)
		res.DisplayCode = disp
		res.CorrectedTo = corr
		for _, c := range pyCands {
			addCand(c)
		}
	}

	// 4. Chinese-English Mixed Input suggestions (English dictionary completions)
	if cfg.MixedEnglish && len(lower) >= 2 {
		engCands := e.queryEnglish(trimmed, lower)
		for _, c := range engCands {
			addCand(c)
		}
	}

	// 5. Emoji trigger from top Chinese candidates or direct keyword (with compatibility fallback)
	if cfg.EmojiTrigger {
		emojiCount := 0
		if ems, ok := e.ds.EmojiByWord[lower]; ok {
			for _, em := range ems {
				if emojiCount >= 2 {
					break
				}
				resolved := data.ResolveEmoji(em, cfg.EmojiFallbackMode)
				addCand(Candidate{
					Text:   resolved.Output,
					Hint:   lower,
					Source: "emoji",
					Badge:  "表情",
					Score:  505000 - emojiCount*100,
				})
				emojiCount++
			}
		}
		limitCheck := len(cands)
		if limitCheck > 4 {
			limitCheck = 4
		}
		for i := 0; i < limitCheck && emojiCount < 2; i++ {
			w := cands[i].Text
			if ems, ok := e.ds.EmojiByWord[w]; ok && len(ems) > 0 {
				resolved := data.ResolveEmoji(ems[0], cfg.EmojiFallbackMode)
				addCand(Candidate{
					Text:   resolved.Output,
					Hint:   w,
					Source: "emoji",
					Badge:  "表情",
					Score:  495000 - emojiCount*100,
				})
				emojiCount++
			}
		}
	}

	// 6. Optional Online Cloud Lexicon (strictly OFF by default; requires explicit OnlineConsent and blocked in PrivacyMode)
	if cfg.Cloud.Enabled && cfg.Cloud.OnlineConsent && cfg.Cloud.Provider != "local_packs" && e.cloudQuerier != nil {
		if !(cfg.Privacy.PrivacyMode && cfg.Privacy.BlockNetworkInPriv) {
			onlineCands := e.cloudQuerier.QueryOnline(lower, cfg)
			for _, oc := range onlineCands {
				addCand(oc)
			}
		}
	}

	// 7. Always keep raw ASCII string as a fallback option at the tail for seamless mixed input
	if cfg.MixedEnglish && !seen[trimmed] {
		addCand(Candidate{
			Text:   trimmed,
			Hint:   "原文",
			Source: "english",
			Badge:  "英文",
			Score:  10,
		})
	}

	// Sort candidates carefully: preserve top exact/phrase/sentence priority by score
	sort.SliceStable(cands, func(i, j int) bool {
		return cands[i].Score > cands[j].Score
	})

	if len(cands) > 45 {
		cands = cands[:45]
	}

	res.Candidates = cands
	res.LatencyUs = time.Since(start).Microseconds()
	return res
}

func (e *Engine) queryShuangpin(lower string, cfg config.Config) ([]Candidate, string) {
	syls, hasPartial := DecodeShuangpin(lower, cfg.ShuangpinScheme)
	if len(syls) == 0 {
		return nil, lower
	}
	disp := strings.Join(syls, "'")
	cands := e.queryFromSyllables(syls, hasPartial, cfg, "shuangpin")
	return cands, disp
}

func freqScore(weight int) int {
	if weight <= 0 {
		return 0
	}
	return int(math.Log10(float64(weight+10)) * 5000.0)
}

func (e *Engine) queryPinyinCore(lower string, cfg config.Config, isCorrection bool) ([]Candidate, string, string) {
	tokens := SegmentPinyin(lower)
	if len(tokens) == 0 {
		return nil, lower, ""
	}
	syls := make([]string, len(tokens))
	hasPartial := false
	hasBad := false
	for i, t := range tokens {
		syls[i] = t.Text
		if t.IsPartial || t.IsInitial {
			hasPartial = true
		}
		if !t.IsFull && !t.IsPartial && !t.IsInitial {
			hasBad = true
		}
	}
	disp := strings.Join(syls, "'")
	joined := strings.Join(syls, " ")
	hasExactFull := len(e.lookupExactWithCloud(joined, cfg)) > 0
	cands := e.queryFromSyllables(syls, hasPartial, cfg, "pinyin")

	// Smart Typo Correction: run whenever enabled and input isn't an exact full-phrase match
	correctedTo := ""
	if cfg.SmartCorrection && !isCorrection && len(lower) >= 3 && !strings.Contains(lower, "'") {
		needsCorrection := hasBad || hasPartial || !hasExactFull
		if needsCorrection {
			corrections := CorrectPinyinTypos(lower)
			for _, corr := range corrections {
				ctoks := SegmentPinyin(corr)
				if len(ctoks) == 0 {
					continue
				}
				csyls := make([]string, len(ctoks))
				for i, t := range ctoks {
					csyls[i] = t.Text
				}
				cJoined := strings.Join(csyls, " ")
				if list := e.lookupExactWithCloud(cJoined, cfg); len(list) > 0 {
					if correctedTo == "" {
						correctedTo = strings.Join(csyls, "'")
					}
					for idx, we := range list {
						if idx >= 3 {
							break
						}
						boost := minInt(40000, e.userBoost(we.code, we.word)/4)
						score := 640000 + freqScore(we.weight) + boost - idx*1200
						if hasBad || hasPartial {
							score += 45000
						}
						cands = append(cands, Candidate{
							Text:   we.word,
							Hint:   "纠错→" + strings.Join(csyls, "'"),
							Source: "typo",
							Badge:  "纠错",
							Score:  score,
							Code:   we.code,
						})
					}
				} else if hasBad || hasPartial {
					if sent, sc := e.viterbiDecode(csyls, cfg); sent != "" {
						if correctedTo == "" {
							correctedTo = strings.Join(csyls, "'")
						}
						cands = append(cands, Candidate{
							Text:   sent,
							Hint:   "纠错→" + strings.Join(csyls, "'"),
							Source: "typo",
							Badge:  "纠错",
							Score:  625000 + minInt(30000, sc),
							Code:   cJoined,
						})
					}
				}
			}
		}
	}

	return cands, disp, correctedTo
}

func (e *Engine) queryFromSyllables(syls []string, hasPartial bool, cfg config.Config, sourceTag string) []Candidate {
	var out []Candidate
	n := len(syls)
	if n == 0 {
		return out
	}

	joined := strings.Join(syls, " ")

	// A. Exact full phrase match (including active cloud packs & user custom words)
	if exactList := e.lookupExactWithCloud(joined, cfg); len(exactList) > 0 {
		for i, we := range exactList {
			if i >= 24 {
				break
			}
			boost := minInt(60000, e.userBoost(we.code, we.word)/2)
			badge := ""
			src := sourceTag
			if we.source == "cloud" {
				badge = "云词"
				src = "cloud"
			} else if boost > 0 {
				src = "user"
			}
			out = append(out, Candidate{
				Text:   we.word,
				Hint:   we.code,
				Source: src,
				Badge:  badge,
				Score:  720000 + freqScore(we.weight) + boost - i*300,
				Code:   we.code,
			})
		}
	}

	// B. Fuzzy Pinyin expansion matches (when enabled)
	if cfg.Fuzzy.Enabled && n <= 4 {
		fuzzyCombos := e.expandFuzzyCombos(syls, cfg.Fuzzy, 16)
		for _, fcode := range fuzzyCombos {
			if fcode == joined {
				continue
			}
			if flist := e.lookupExactWithCloud(fcode, cfg); len(flist) > 0 {
				for i, we := range flist {
					if i >= 6 {
						break
					}
					boost := minInt(40000, e.userBoost(we.code, we.word)/3)
					out = append(out, Candidate{
						Text:   we.word,
						Hint:   "模糊:" + fcode,
						Source: "fuzzy",
						Badge:  "模糊",
						Score:  610000 + freqScore(we.weight) + boost - i*400,
						Code:   we.code,
					})
				}
			}
		}
	}

	// C. Viterbi Full-Sentence Decoding for 2+ syllables (skip when input has partial/single-consonant noise unless all valid)
	if n >= 2 {
		if sent, sc := e.viterbiDecode(syls, cfg); sent != "" {
			base := 665000
			if hasPartial {
				base = 520000
			}
			out = append(out, Candidate{
				Text:   sent,
				Hint:   joined,
				Source: "sentence",
				Badge:  "整句",
				Score:  base + minInt(35000, sc),
				Code:   joined,
			})
		}
	}

	// D. Initial-abbreviation (简拼) lookup e.g. "bj" -> "北京", "srf" -> "输入法", "zgr" -> "中国人"
	allShort := true
	var initKey strings.Builder
	for _, s := range syls {
		if len(s) > 2 || (len(s) == 2 && s != "zh" && s != "ch" && s != "sh") {
			allShort = false
		}
		if len(s) > 0 {
			initKey.WriteByte(s[0])
		}
	}
	if n >= 2 && allShort {
		ik := initKey.String()
		if ilist, ok := e.pyInitials[ik]; ok {
			for i, we := range ilist {
				if i >= 12 {
					break
				}
				if matchesInitialTokens(we.code, syls, cfg.Fuzzy) {
					boost := minInt(40000, e.userBoost(we.code, we.word)/3)
					out = append(out, Candidate{
						Text:   we.word,
						Hint:   we.code,
						Source: sourceTag,
						Score:  565000 + freqScore(we.weight) + boost - i*350,
						Code:   we.code,
					})
				}
			}
		}
		// Check offline local domain packs initial index (100% local, zero network)
		for _, pid := range cfg.Cloud.ActivePacks {
			if pidx, ok := e.cloudIndex[pid]; ok {
				for i, we := range pidx["init:"+ik] {
					if i >= 4 {
						break
					}
					if matchesInitialTokens(we.code, syls, cfg.Fuzzy) {
						out = append(out, Candidate{
							Text:   we.word,
							Hint:   we.code,
							Source: "pack",
							Badge:  "词包",
							Score:  560000 + freqScore(we.weight),
							Code:   we.code,
						})
					}
				}
			}
		}
	}

	// E. Prefix completion for a single partial syllable (e.g., typing "zhon" -> "zhong" -> 中/种/重)
	if n == 1 && (hasPartial || !ValidSyllables[syls[0]]) {
		pref := syls[0]
		if matchingSyls, ok := e.pyByPrefix[pref]; ok {
			for _, ms := range matchingSyls {
				if list, ok := e.pySingle[ms]; ok {
					for i, we := range list {
						if i >= 4 {
							break
						}
						boost := minInt(30000, e.userBoost(we.code, we.word)/3)
						out = append(out, Candidate{
							Text:   we.word,
							Hint:   ms,
							Source: sourceTag,
							Score:  340000 + freqScore(we.weight) + boost - (len(ms)-len(pref))*4000,
							Code:   ms,
						})
					}
				}
			}
		}
	}

	// F. Partial-prefix matches for multi-syllable input (ALWAYS ranked below full matches)
	if n >= 2 {
		for prefixLen := n - 1; prefixLen >= 1; prefixLen-- {
			subCode := strings.Join(syls[:prefixLen], " ")
			if plist := e.lookupExactWithCloud(subCode, cfg); len(plist) > 0 {
				capN := 4
				if prefixLen == 1 {
					capN = 8
				}
				for i, we := range plist {
					if i >= capN {
						break
					}
					boost := minInt(20000, e.userBoost(we.code, we.word)/4)
					out = append(out, Candidate{
						Text:       we.word,
						Hint:       we.code,
						Source:     sourceTag,
						Score:      200000 + prefixLen*35000 + freqScore(we.weight) + boost - i*400,
						Code:       we.code,
						ConsumeLen: len(strings.Join(syls[:prefixLen], "")),
					})
				}
			}
		}
	}

	return out
}

func matchesInitialTokens(fullCode string, syls []string, fz config.FuzzyConfig) bool {
	parts := strings.Split(fullCode, " ")
	if len(parts) != len(syls) {
		return false
	}
	for i, s := range syls {
		p := parts[i]
		if strings.HasPrefix(p, s) {
			continue
		}
		if fz.Enabled {
			matched := false
			for _, fv := range ExpandFuzzySyllable(s, fz) {
				if strings.HasPrefix(p, fv) {
					matched = true
					break
				}
			}
			if matched {
				continue
			}
		}
		return false
	}
	return true
}

func (e *Engine) lookupExactWithCloud(code string, cfg config.Config) []wordEntry {
	var res []wordEntry
	// Custom user words first
	for _, cw := range e.userDict.CustomWords {
		if cw.Code == code {
			res = append(res, wordEntry{word: cw.Word, code: cw.Code, weight: cw.Weight + 50000, source: "user"})
		}
	}
	// Active offline local domain packs (100% local, zero outbound network)
	for _, pid := range cfg.Cloud.ActivePacks {
		if pidx, ok := e.cloudIndex[pid]; ok {
			if cl, ok := pidx[code]; ok {
				res = append(res, cl...)
			}
		}
	}
	// Core dictionary
	if core, ok := e.pyExact[code]; ok {
		res = append(res, core...)
	}
	if len(res) > 1 {
		sort.SliceStable(res, func(i, j int) bool {
			wi := res[i].weight + e.userBoost(res[i].code, res[i].word)
			wj := res[j].weight + e.userBoost(res[j].code, res[j].word)
			return wi > wj
		})
	}
	return res
}

func (e *Engine) expandFuzzyCombos(syls []string, fz config.FuzzyConfig, limit int) []string {
	combos := []string{""}
	for _, s := range syls {
		vars := ExpandFuzzySyllable(s, fz)
		if len(vars) > 4 {
			vars = vars[:4]
		}
		next := make([]string, 0, len(combos)*len(vars))
		for _, c := range combos {
			for _, v := range vars {
				if c == "" {
					next = append(next, v)
				} else {
					next = append(next, c+" "+v)
				}
				if len(next) >= limit {
					break
				}
			}
			if len(next) >= limit {
				break
			}
		}
		combos = next
	}
	return combos
}

// viterbiDecode finds the highest-probability full-sentence Chinese word segmentation for a syllable sequence.
func (e *Engine) viterbiDecode(syls []string, cfg config.Config) (string, int) {
	n := len(syls)
	if n == 0 {
		return "", 0
	}

	type node struct {
		score float64
		prev  int
		word  string
	}
	const negInf = -1e18
	dp := make([]node, n+1)
	for i := 1; i <= n; i++ {
		dp[i].score = negInf
	}
	dp[0].score = 0

	for i := 0; i < n; i++ {
		if dp[i].score <= negInf/2 {
			continue
		}
		maxSpan := 5
		if i+maxSpan > n {
			maxSpan = n - i
		}
		for span := 1; span <= maxSpan; span++ {
			subCode := strings.Join(syls[i:i+span], " ")
			cands := e.lookupExactWithCloud(subCode, cfg)

			var bestWord string
			var bestWt int
			if len(cands) > 0 {
				bestWord = cands[0].word
				bestWt = cands[0].weight + e.userBoost(subCode, bestWord)
			} else if span == 1 {
				// Try prefix or fuzzy fallback for single syllable
				if cfg.Fuzzy.Enabled {
					for _, fv := range ExpandFuzzySyllable(syls[i], cfg.Fuzzy) {
						if fl := e.pySingle[fv]; len(fl) > 0 {
							bestWord = fl[0].word
							bestWt = fl[0].weight / 2
							break
						}
					}
				}
				if bestWord == "" {
					if mlist := e.pyByPrefix[syls[i]]; len(mlist) > 0 {
						if sl := e.pySingle[mlist[0]]; len(sl) > 0 {
							bestWord = sl[0].word
							bestWt = sl[0].weight / 4
						}
					}
				}
			}

			if bestWord == "" {
				continue
			}

			// Scale log-frequency per syllable covered so a 2-char phrase (e.g. 北京) competes fairly against two 1-char splits (被+经),
			// plus a strong multi-character phrase cohesion bonus.
			perSyl := math.Log10(float64(bestWt+10)) * 10.0
			gain := perSyl * float64(span)
			if span >= 2 {
				gain += float64(span-1) * 24.0
			} else {
				gain -= 6.0 // Mild penalty for isolated 1-char splits vs multi-char words
			}
			// Bigram transition bonus
			if dp[i].word != "" {
				if nxtList, ok := e.ds.Bigrams[dp[i].word]; ok {
					for _, nx := range nxtList {
						if nx.Word == bestWord {
							gain += 12.0
							break
						}
					}
				}
				if uMap, ok := e.userDict.Bigrams[dp[i].word]; ok {
					if cnt := uMap[bestWord]; cnt > 0 {
						gain += math.Min(18.0, float64(cnt)*4.0)
					}
				}
			}

			nextScore := dp[i].score + gain
			if nextScore > dp[i+span].score {
				dp[i+span] = node{score: nextScore, prev: i, word: bestWord}
			}
		}
	}

	if dp[n].score <= negInf/2 {
		return "", 0
	}

	var parts []string
	for cur := n; cur > 0; {
		parts = append(parts, dp[cur].word)
		cur = dp[cur].prev
	}
	for l, r := 0, len(parts)-1; l < r; l, r = l+1, r-1 {
		parts[l], parts[r] = parts[r], parts[l]
	}
	sentence := strings.Join(parts, "")
	return sentence, int(dp[n].score * 100)
}

func (e *Engine) queryWubi(lower string, table map[string][]wordEntry, keys []string, cfg config.Config, mixed bool) ([]Candidate, string) {
	var out []Candidate
	if lower == "" {
		return out, ""
	}

	// Wildcard 'z' reverse lookup: z + pinyin shows Chinese characters with their Wubi code hint!
	if strings.HasPrefix(lower, "z") && len(lower) > 1 && (len(lower) > 4 || !strings.Contains(lower[1:], "z")) {
		pyPart := lower[1:]
		pyCands, disp, _ := e.queryPinyinCore(pyPart, cfg, false)
		for i, c := range pyCands {
			if i >= 12 {
				break
			}
			c.Hint = "反查:" + disp
			c.Badge = "反查"
			out = append(out, c)
		}
		return out, "z'" + disp
	}

	// Exact Wubi code match
	if list, ok := table[lower]; ok {
		for i, we := range list {
			if i >= 18 {
				break
			}
			boost := minInt(60000, e.userBoost("wb:"+we.code, we.word)/2)
			out = append(out, Candidate{
				Text:   we.word,
				Hint:   we.code,
				Source: "wubi",
				Badge:  "五笔",
				Score:  740000 + freqScore(we.weight) + boost - i*500,
				Code:   "wb:" + we.code,
			})
		}
	}

	// Wildcard 'z' pattern matching inside Wubi code (e.g. "azg" matches "a_g")
	if strings.Contains(lower, "z") && len(lower) <= 4 {
		matched := 0
		for _, k := range keys {
			if len(k) != len(lower) {
				continue
			}
			ok := true
			for i := 0; i < len(lower); i++ {
				if lower[i] != 'z' && lower[i] != k[i] {
					ok = false
					break
				}
			}
			if ok {
				for _, we := range table[k] {
					out = append(out, Candidate{
						Text:   we.word,
						Hint:   k,
						Source: "wubi",
						Badge:  "万能z",
						Score:  620000 + freqScore(we.weight),
						Code:   "wb:" + k,
					})
					matched++
					if matched >= 16 {
						return out, lower
					}
				}
			}
		}
		return out, lower
	}

	// Prefix completion for 1..3 code length using binary search on sorted keys
	if len(lower) < 4 {
		idx := sort.SearchStrings(keys, lower)
		added := 0
		for i := idx; i < len(keys) && added < 16; i++ {
			k := keys[i]
			if !strings.HasPrefix(k, lower) {
				break
			}
			if k == lower {
				continue
			}
			for _, we := range table[k] {
				out = append(out, Candidate{
					Text:   we.word,
					Hint:   k,
					Source: "wubi",
					Badge:  "五笔",
					Score:  480000 - (len(k)-len(lower))*20000 + freqScore(we.weight),
					Code:   "wb:" + k,
				})
				added++
				if added >= 16 {
					break
				}
			}
		}
	}

	if mixed && len(out) > 10 {
		out = out[:10]
	}
	return out, lower
}

func (e *Engine) queryEnglish(raw, lower string) []Candidate {
	var out []Candidate
	// Exact English match
	if list, ok := e.englishExact[lower]; ok {
		for _, we := range list {
			txt := we.word
			if raw != lower {
				txt = raw
			}
			score := 430000 + freqScore(we.weight)
			// If input isn't a valid Chinese syllable at all (e.g., "vscode", "python", "github", "jovqo"), boost English to top!
			toks := SegmentPinyin(lower)
			hasInvalid := false
			for _, t := range toks {
				if !t.IsFull {
					hasInvalid = true
					break
				}
			}
			if hasInvalid || lower == "jovqo" || lower == "ok" || lower == "api" {
				score = 735000 + freqScore(we.weight)
			}
			out = append(out, Candidate{
				Text:   txt,
				Hint:   "EN",
				Source: "english",
				Badge:  "英文",
				Score:  score,
				Code:   lower,
			})
		}
	}

	// Prefix completion for 3+ chars
	if len(lower) >= 3 {
		bucket := e.englishPref[lower[:2]]
		added := 0
		for _, we := range bucket {
			if strings.HasPrefix(we.code, lower) && we.code != lower {
				out = append(out, Candidate{
					Text:   we.word,
					Hint:   "EN",
					Source: "english",
					Badge:  "英文",
					Score:  310000 + freqScore(we.weight) - (len(we.code)-len(lower))*4000,
					Code:   we.code,
				})
				added++
				if added >= 4 {
					break
				}
			}
		}
	}
	return out
}

// PredictNext provides Intelligent Association (智能联想) candidates after committing a phrase.
func (e *Engine) PredictNext(lastCommitted string, cfg config.Config) []Candidate {
	if !cfg.SmartAssociation || lastCommitted == "" {
		return nil
	}

	e.mu.RLock()
	defer e.mu.RUnlock()

	runes := []rune(lastCommitted)
	seen := make(map[string]bool, 16)
	var out []Candidate

	add := func(w string, score int, hint string) {
		if w == "" || seen[w] {
			return
		}
		seen[w] = true
		out = append(out, Candidate{
			Text:   w,
			Hint:   hint,
			Source: "assoc",
			Badge:  "联想",
			Score:  score,
		})
	}

	// Check suffixes of length 4, 3, 2, 1 (longer context gets higher priority)
	for l := minInt(len(runes), 4); l >= 1; l-- {
		ctx := string(runes[len(runes)-l:])
		// User-learned bigrams first
		if uNext, ok := e.userDict.Bigrams[ctx]; ok {
			for w, cnt := range uNext {
				add(w, 200000+l*20000+cnt*5000, "习惯联想")
			}
		}
		// Built-in 14,000-prefix association table
		if bNext, ok := e.ds.Bigrams[ctx]; ok {
			for _, it := range bNext {
				add(it.Word, 100000+l*15000+it.Weight, "智能联想")
			}
		}
		if len(out) >= 12 {
			break
		}
	}

	sort.SliceStable(out, func(i, j int) bool {
		return out[i].Score > out[j].Score
	})
	if len(out) > 9 {
		out = out[:9]
	}
	return out
}

// Learn records a committed selection into user dictionary & bigrams unless Privacy Mode pauses learning.
func (e *Engine) Learn(prevWord, word, code string, cfg config.Config) bool {
	if word == "" {
		return false
	}
	// Privacy Mode hard guard: do not record user words or bigrams!
	if cfg.Privacy.PrivacyMode && cfg.Privacy.PauseLearningInPriv {
		return false
	}

	e.mu.Lock()
	if code != "" {
		key := code + "\t" + word
		e.userDict.WordFreq[key] += 2500
		if e.userDict.WordFreq[key] > 250000 {
			e.userDict.WordFreq[key] = 250000
		}
	}
	if prevWord != "" && prevWord != word {
		pr := []rune(prevWord)
		if len(pr) > 2 {
			prevWord = string(pr[len(pr)-2:])
		}
		if e.userDict.Bigrams[prevWord] == nil {
			e.userDict.Bigrams[prevWord] = make(map[string]int)
		}
		e.userDict.Bigrams[prevWord][word]++
	}
	e.userDict.UpdatedAt = time.Now().Format(time.RFC3339)
	e.mu.Unlock()

	_ = e.saveUserDict()
	return true
}

func (e *Engine) userBoost(code, word string) int {
	if code == "" || word == "" {
		return 0
	}
	return e.userDict.WordFreq[code+"\t"+word]
}

// FormatPunctuation converts ASCII punctuation to smart Chinese full-width punctuation with quote pairing & number awareness.
func (e *Engine) FormatPunctuation(ch byte, prevRune rune, cfg config.Config) string {
	if !cfg.ChineseMode || !cfg.FullWidthPunc {
		return string(ch)
	}
	// Keep half-width decimal point / time colon / thousand comma right after digits (e.g. 3.14, 12:30)
	if unicode.IsDigit(prevRune) && (ch == '.' || ch == ':' || ch == ',') {
		return string(ch)
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	switch ch {
	case ',':
		return "，"
	case '.':
		return "。"
	case '?':
		return "？"
	case '!':
		return "！"
	case ':':
		return "："
	case ';':
		return "；"
	case '(':
		return "（"
	case ')':
		return "）"
	case '[':
		return "【"
	case ']':
		return "】"
	case '<':
		return "《"
	case '>':
		return "》"
	case '\\':
		return "、"
	case '^':
		return "……"
	case '_':
		return "——"
	case '~':
		return "～"
	case '$':
		return "￥"
	case '"':
		e.doubleQuoteOpen = !e.doubleQuoteOpen
		if e.doubleQuoteOpen {
			return "“"
		}
		return "”"
	case '\'':
		e.singleQuoteOpen = !e.singleQuoteOpen
		if e.singleQuoteOpen {
			return "‘"
		}
		return "’"
	default:
		return string(ch)
	}
}

// ExpandMacro resolves dynamic placeholders inside Quick Phrases.
func ExpandMacro(content string) string {
	now := time.Now()
	weekdays := []string{"星期日", "星期一", "星期二", "星期三", "星期四", "星期五", "星期六"}
	repl := strings.NewReplacer(
		"{{date}}", now.Format("2006年01月02日"),
		"{{iso_date}}", now.Format("2006-01-02"),
		"{{time}}", now.Format("15:04:05"),
		"{{datetime}}", now.Format("2006-01-02 15:04:05"),
		"{{weekday}}", weekdays[now.Weekday()],
		"{{year}}", fmt.Sprintf("%d", now.Year()),
	)
	return repl.Replace(content)
}

// ExportUserDict returns a deep copy of the user dictionary for backup/sync.
func (e *Engine) ExportUserDict() UserDictData {
	e.mu.RLock()
	defer e.mu.RUnlock()
	cp := UserDictData{
		UpdatedAt:   e.userDict.UpdatedAt,
		WordFreq:    make(map[string]int, len(e.userDict.WordFreq)),
		Bigrams:     make(map[string]map[string]int, len(e.userDict.Bigrams)),
		CustomWords: append([]data.DictEntry(nil), e.userDict.CustomWords...),
	}
	for k, v := range e.userDict.WordFreq {
		cp.WordFreq[k] = v
	}
	for k, m := range e.userDict.Bigrams {
		sub := make(map[string]int, len(m))
		for k2, v2 := range m {
			sub[k2] = v2
		}
		cp.Bigrams[k] = sub
	}
	return cp
}

// MergeUserDict performs conflict-free max/union merge of incoming user dictionary data.
func (e *Engine) MergeUserDict(incoming UserDictData) int {
	e.mu.Lock()
	added := 0
	for k, v := range incoming.WordFreq {
		if v > e.userDict.WordFreq[k] {
			e.userDict.WordFreq[k] = v
			added++
		}
	}
	for prev, m := range incoming.Bigrams {
		if e.userDict.Bigrams[prev] == nil {
			e.userDict.Bigrams[prev] = make(map[string]int)
		}
		for nxt, cnt := range m {
			if cnt > e.userDict.Bigrams[prev][nxt] {
				e.userDict.Bigrams[prev][nxt] = cnt
				added++
			}
		}
	}
	existing := make(map[string]bool, len(e.userDict.CustomWords))
	for _, cw := range e.userDict.CustomWords {
		existing[cw.Code+"\t"+cw.Word] = true
	}
	for _, cw := range incoming.CustomWords {
		k := cw.Code + "\t" + cw.Word
		if !existing[k] && cw.Word != "" && cw.Code != "" {
			e.userDict.CustomWords = append(e.userDict.CustomWords, cw)
			existing[k] = true
			added++
		}
	}
	e.userDict.UpdatedAt = time.Now().Format(time.RFC3339)
	e.mu.Unlock()
	_ = e.saveUserDict()
	return added
}

// ImportCustomText parses user-supplied TSV/space-delimited lines ("词语\tpin yin\tweight") into custom words.
func (e *Engine) ImportCustomText(rawText string) int {
	lines := strings.Split(rawText, "\n")
	var entries []data.DictEntry
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) < 2 {
			parts = strings.SplitN(line, ",", 3)
		}
		if len(parts) < 2 {
			continue
		}
		word := strings.TrimSpace(parts[0])
		code := strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(parts[1])), " "))
		if word == "" || code == "" {
			continue
		}
		entries = append(entries, data.DictEntry{Word: word, Code: code, Weight: 60000})
	}
	return e.MergeUserDict(UserDictData{CustomWords: entries})
}

// ClearUserHistory clears learned word frequencies and bigrams (privacy wipe).
func (e *Engine) ClearUserHistory() error {
	e.mu.Lock()
	e.userDict.WordFreq = make(map[string]int)
	e.userDict.Bigrams = make(map[string]map[string]int)
	e.userDict.UpdatedAt = time.Now().Format(time.RFC3339)
	e.mu.Unlock()
	return e.saveUserDict()
}

// Stats returns dictionary metrics for the dashboard.
func (e *Engine) Stats() map[string]interface{} {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return map[string]interface{}{
		"pinyin_entries":   len(e.ds.PinyinEntries),
		"wubi86_entries":   len(e.ds.Wubi86Entries),
		"wubi98_entries":   len(e.ds.Wubi98Entries),
		"stroke_templates": len(e.ds.StrokeEntries),
		"english_words":    len(e.ds.EnglishWords),
		"emoji_mappings":   len(e.ds.EmojiByWord),
		"bigram_prefixes":  len(e.ds.Bigrams),
		"cloud_packs":      len(e.ds.CloudPacks),
		"user_learned":     len(e.userDict.WordFreq),
		"user_custom":      len(e.userDict.CustomWords),
		"hotword_entries":  len(e.hotwords),
	}
}

func (e *Engine) loadUserDict() error {
	raw, err := os.ReadFile(e.userDictPath)
	if err != nil {
		return err
	}
	var ud UserDictData
	if err := json.Unmarshal(raw, &ud); err != nil {
		return err
	}
	if ud.WordFreq == nil {
		ud.WordFreq = make(map[string]int)
	}
	if ud.Bigrams == nil {
		ud.Bigrams = make(map[string]map[string]int)
	}
	e.userDict = ud
	return nil
}

func (e *Engine) saveUserDict() error {
	e.mu.RLock()
	raw, err := json.MarshalIndent(e.userDict, "", "  ")
	e.mu.RUnlock()
	if err != nil {
		return err
	}
	tmp := e.userDictPath + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, e.userDictPath)
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
