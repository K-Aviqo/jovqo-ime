package data

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"embed"
	"encoding/json"
	"io"
	"strconv"
	"strings"
)

//go:embed assets/*.gz
var assetsFS embed.FS

// DictEntry represents a word with its phonetic/shape code and frequency weight.
type DictEntry struct {
	Word   string
	Code   string
	Weight int
}

// AssocItem is a predicted next phrase with score.
type AssocItem struct {
	Word   string
	Weight int
}

// StrokeEntry holds a Chinese character's standard stroke sequence (h/s/p/n/z) and frequency.
type StrokeEntry struct {
	Char   string
	Seq    string // h=横, s=竖, p=撇, n=捺/点, z=折
	Weight int
}

// CloudPack represents an offline/cloud domain vocabulary package.
type CloudPack struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Entries     [][]interface{} `json:"entries"`
	Parsed      []DictEntry     `json:"-"`
}

// Dataset holds all embedded dictionaries loaded into fast in-memory structures.
type Dataset struct {
	PinyinEntries []DictEntry
	Wubi86Entries []DictEntry
	Wubi98Entries []DictEntry
	StrokeEntries []StrokeEntry
	EnglishWords  []DictEntry
	EmojiByWord   map[string][]string
	Bigrams       map[string][]AssocItem
	CloudPacks    map[string]*CloudPack
}

func openGzip(name string) (*bufio.Scanner, io.Closer, error) {
	raw, err := assetsFS.ReadFile("assets/" + name)
	if err != nil {
		return nil, nil, err
	}
	gz, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, nil, err
	}
	sc := bufio.NewScanner(gz)
	buf := make([]byte, 0, 128*1024)
	sc.Buffer(buf, 1024*1024)
	return sc, gz, nil
}

// LoadAll unpacks all embedded gzipped dictionary assets into memory.
func LoadAll() (*Dataset, error) {
	ds := &Dataset{
		PinyinEntries: make([]DictEntry, 0, 62000),
		Wubi86Entries: make([]DictEntry, 0, 56000),
		Wubi98Entries: make([]DictEntry, 0, 53000),
		StrokeEntries: make([]StrokeEntry, 0, 10500),
		EnglishWords:  make([]DictEntry, 0, 14500),
		EmojiByWord:   make(map[string][]string, 5000),
		Bigrams:       make(map[string][]AssocItem, 15000),
		CloudPacks:    make(map[string]*CloudPack, 8),
	}

	// 1. Pinyin
	if sc, cl, err := openGzip("pinyin.tsv.gz"); err == nil {
		for sc.Scan() {
			parts := strings.Split(sc.Text(), "\t")
			if len(parts) < 3 {
				continue
			}
			wt, _ := strconv.Atoi(parts[2])
			ds.PinyinEntries = append(ds.PinyinEntries, DictEntry{
				Word:   parts[0],
				Code:   parts[1],
				Weight: wt,
			})
		}
		_ = cl.Close()
	} else {
		return nil, err
	}

	// 2. Wubi86
	if sc, cl, err := openGzip("wubi86.tsv.gz"); err == nil {
		for sc.Scan() {
			parts := strings.Split(sc.Text(), "\t")
			if len(parts) < 3 {
				continue
			}
			wt, _ := strconv.Atoi(parts[2])
			ds.Wubi86Entries = append(ds.Wubi86Entries, DictEntry{
				Code:   parts[0],
				Word:   parts[1],
				Weight: wt,
			})
		}
		_ = cl.Close()
	} else {
		return nil, err
	}

	// 3. Wubi98
	if sc, cl, err := openGzip("wubi98.tsv.gz"); err == nil {
		for sc.Scan() {
			parts := strings.Split(sc.Text(), "\t")
			if len(parts) < 3 {
				continue
			}
			wt, _ := strconv.Atoi(parts[2])
			ds.Wubi98Entries = append(ds.Wubi98Entries, DictEntry{
				Code:   parts[0],
				Word:   parts[1],
				Weight: wt,
			})
		}
		_ = cl.Close()
	} else {
		return nil, err
	}

	// 4. Strokes
	if sc, cl, err := openGzip("strokes.tsv.gz"); err == nil {
		for sc.Scan() {
			parts := strings.Split(sc.Text(), "\t")
			if len(parts) < 3 {
				continue
			}
			wt, _ := strconv.Atoi(parts[2])
			ds.StrokeEntries = append(ds.StrokeEntries, StrokeEntry{
				Char:   parts[0],
				Seq:    parts[1],
				Weight: wt,
			})
		}
		_ = cl.Close()
	} else {
		return nil, err
	}

	// 5. English
	if sc, cl, err := openGzip("english.tsv.gz"); err == nil {
		for sc.Scan() {
			parts := strings.Split(sc.Text(), "\t")
			if len(parts) < 2 {
				continue
			}
			wt, _ := strconv.Atoi(parts[1])
			ds.EnglishWords = append(ds.EnglishWords, DictEntry{
				Word:   parts[0],
				Code:   strings.ToLower(parts[0]),
				Weight: wt,
			})
		}
		_ = cl.Close()
	} else {
		return nil, err
	}

	// 6. Emoji
	if sc, cl, err := openGzip("emoji.tsv.gz"); err == nil {
		for sc.Scan() {
			parts := strings.Split(sc.Text(), "\t")
			if len(parts) < 2 {
				continue
			}
			ds.EmojiByWord[parts[0]] = strings.Fields(parts[1])
		}
		_ = cl.Close()
	} else {
		return nil, err
	}

	// 7. Bigrams
	if sc, cl, err := openGzip("bigrams.tsv.gz"); err == nil {
		for sc.Scan() {
			parts := strings.Split(sc.Text(), "\t")
			if len(parts) < 2 {
				continue
			}
			rawItems := strings.Split(parts[1], ",")
			list := make([]AssocItem, 0, len(rawItems))
			for _, it := range rawItems {
				idx := strings.LastIndex(it, ":")
				if idx <= 0 {
					continue
				}
				wt, _ := strconv.Atoi(it[idx+1:])
				list = append(list, AssocItem{Word: it[:idx], Weight: wt})
			}
			if len(list) > 0 {
				ds.Bigrams[parts[0]] = list
			}
		}
		_ = cl.Close()
	} else {
		return nil, err
	}

	// 8. Cloud Packs
	if raw, err := assetsFS.ReadFile("assets/cloud_packs.json.gz"); err == nil {
		gz, err := gzip.NewReader(bytes.NewReader(raw))
		if err == nil {
			var packs map[string]*CloudPack
			if err := json.NewDecoder(gz).Decode(&packs); err == nil {
				for id, p := range packs {
					p.ID = id
					for _, row := range p.Entries {
						if len(row) < 3 {
							continue
						}
						w, _ := row[0].(string)
						py, _ := row[1].(string)
						wtF, _ := row[2].(float64)
						if w != "" && py != "" {
							p.Parsed = append(p.Parsed, DictEntry{
								Word:   w,
								Code:   py,
								Weight: int(wtF),
							})
						}
					}
					ds.CloudPacks[id] = p
				}
			}
			_ = gz.Close()
		}
	}

	return ds, nil
}
