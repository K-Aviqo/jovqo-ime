package modules

import (
	"math"
	"sort"

	"jovqo-ime/internal/data"
)

// Point represents one captured stylus/mouse coordinate on the handwriting canvas.
type Point struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// Stroke is one continuous pen-down to pen-up path.
type Stroke []Point

// HandwritingCandidate is a recognized Chinese character with confidence score.
type HandwritingCandidate struct {
	Char       string  `json:"char"`
	StrokeSeq  string  `json:"stroke_seq"`
	Confidence float64 `json:"confidence"`
}

// HandwritingResult holds recognized candidates plus the extracted stroke classification sequence.
type HandwritingResult struct {
	DetectedStrokes string                 `json:"detected_strokes"`
	StrokeCount     int                    `json:"stroke_count"`
	Candidates      []HandwritingCandidate `json:"candidates"`
}

// HandwritingRecognizer matches drawn strokes against 10,000 standard Hanzi stroke templates
// combined with geometric disambiguation (aspect ratio, intersections, relative stroke layout).
type HandwritingRecognizer struct {
	byCount map[int][]data.StrokeEntry
	all     []data.StrokeEntry
}

// NewHandwritingRecognizer indexes the embedded 10,000-character stroke database by stroke count.
func NewHandwritingRecognizer(entries []data.StrokeEntry) *HandwritingRecognizer {
	hr := &HandwritingRecognizer{
		byCount: make(map[int][]data.StrokeEntry, 32),
		all:     entries,
	}
	for _, e := range entries {
		n := len(e.Seq)
		hr.byCount[n] = append(hr.byCount[n], e)
	}
	return hr
}

// Recognize analyzes drawn strokes and returns top matching Chinese characters.
func (hr *HandwritingRecognizer) Recognize(strokes []Stroke, limit int) HandwritingResult {
	if limit <= 0 {
		limit = 12
	}
	// Filter empty strokes
	valid := make([]Stroke, 0, len(strokes))
	for _, st := range strokes {
		if len(st) >= 1 {
			valid = append(valid, st)
		}
	}
	if len(valid) == 0 {
		return HandwritingResult{}
	}

	// Compute overall bounding box to normalize dot size & spatial geometry
	minX, minY := math.MaxFloat64, math.MaxFloat64
	maxX, maxY := -math.MaxFloat64, -math.MaxFloat64
	for _, st := range valid {
		for _, p := range st {
			if p.X < minX {
				minX = p.X
			}
			if p.Y < minY {
				minY = p.Y
			}
			if p.X > maxX {
				maxX = p.X
			}
			if p.Y > maxY {
				maxY = p.Y
			}
		}
	}
	boxW := math.Max(1.0, maxX-minX)
	boxH := math.Max(1.0, maxY-minY)
	diag := math.Hypot(boxW, boxH)
	if diag < 10 {
		diag = 100
	}

	// Classify each stroke into primary + optional secondary ambiguous type (h/s/p/n/z)
	primary := make([]byte, len(valid))
	secondary := make([]byte, len(valid))
	for i, st := range valid {
		p, s := classifyStroke(st, diag)
		primary[i] = p
		secondary[i] = s
	}
	seq := string(primary)
	nStrokes := len(valid)

	// Gather candidates with stroke count nStrokes, and tolerance ±1 for multi-stroke chars
	type scored struct {
		entry data.StrokeEntry
		score float64
	}
	var pool []scored

	scoreBucket := func(bucket []data.StrokeEntry, countPenalty float64) {
		for _, e := range bucket {
			dist := strokeSeqDistance(primary, secondary, e.Seq)
			maxAllowed := 1.6
			if nStrokes >= 5 {
				maxAllowed = float64(nStrokes) * 0.38
			}
			if dist > maxAllowed {
				continue
			}
			// Base similarity + log-frequency bonus so common chars win naturally
			freqBonus := math.Log10(float64(e.Weight+10)) * 6.5
			sim := 100.0 - dist*26.0 - countPenalty + freqBonus
			sim += geometricBoost(e.Char, valid, minX, minY, boxW, boxH)
			pool = append(pool, scored{entry: e, score: sim})
		}
	}

	scoreBucket(hr.byCount[nStrokes], 0)
	if nStrokes >= 3 {
		scoreBucket(hr.byCount[nStrokes-1], 14.0)
		scoreBucket(hr.byCount[nStrokes+1], 14.0)
	}

	// Fallback if too few matches: match by stroke count + stroke-type bag similarity (tolerates stroke order mistakes!)
	if len(pool) < 6 {
		bagInput := strokeBag(seq)
		for _, e := range hr.byCount[nStrokes] {
			bagDiff := bagDistance(bagInput, strokeBag(e.Seq))
			if bagDiff <= 2 {
				freqBonus := math.Log10(float64(e.Weight+10)) * 5.0
				pool = append(pool, scored{
					entry: e,
					score: 62.0 - float64(bagDiff)*12.0 + freqBonus,
				})
			}
		}
	}

	sort.Slice(pool, func(i, j int) bool {
		if math.Abs(pool[i].score-pool[j].score) > 0.01 {
			return pool[i].score > pool[j].score
		}
		return pool[i].entry.Weight > pool[j].entry.Weight
	})

	seen := make(map[string]bool, limit)
	cands := make([]HandwritingCandidate, 0, limit)
	for _, s := range pool {
		if seen[s.entry.Char] {
			continue
		}
		seen[s.entry.Char] = true
		conf := math.Max(0.15, math.Min(0.99, s.score/125.0))
		cands = append(cands, HandwritingCandidate{
			Char:       s.entry.Char,
			StrokeSeq:  s.entry.Seq,
			Confidence: math.Round(conf*100) / 100,
		})
		if len(cands) >= limit {
			break
		}
	}

	return HandwritingResult{
		DetectedStrokes: seq,
		StrokeCount:     nStrokes,
		Candidates:      cands,
	}
}

// classifyStroke maps a raw stylus stroke to standard five-stroke type:
// h = 横/提, s = 竖, p = 撇, n = 捺/点, z = 折/钩/弯
func classifyStroke(st Stroke, diag float64) (byte, byte) {
	if len(st) < 2 {
		return 'n', 'h'
	}
	pts := resampleStroke(st, 16)
	start := pts[0]
	end := pts[len(pts)-1]

	dx := end.X - start.X
	dy := end.Y - start.Y
	chord := math.Hypot(dx, dy)

	pathLen := 0.0
	for i := 1; i < len(pts); i++ {
		pathLen += math.Hypot(pts[i].X-pts[i-1].X, pts[i].Y-pts[i-1].Y)
	}

	// Very short stroke => dot (点 = n)
	if pathLen < diag*0.13 && chord < diag*0.12 {
		return 'n', 'h'
	}

	// Check for significant corner / bend -> 'z' (折)
	// Measure max perpendicular deviation from chord AND sharp direction change
	maxDev := 0.0
	bendIdx := -1
	for i := 2; i < len(pts)-2; i++ {
		d := pointLineDist(pts[i], start, end)
		if d > maxDev {
			maxDev = d
			bendIdx = i
		}
	}

	straightness := chord / math.Max(pathLen, 1e-6)
	if bendIdx > 0 && (maxDev > pathLen*0.17 || straightness < 0.78) {
		v1x := pts[bendIdx].X - start.X
		v1y := pts[bendIdx].Y - start.Y
		v2x := end.X - pts[bendIdx].X
		v2y := end.Y - pts[bendIdx].Y
		len1 := math.Hypot(v1x, v1y)
		len2 := math.Hypot(v2x, v2y)
		if len1 > pathLen*0.18 && len2 > pathLen*0.18 {
			cosA := (v1x*v2x + v1y*v2y) / (len1 * len2)
			cosA = math.Max(-1.0, math.Min(1.0, cosA))
			turnDeg := math.Acos(cosA) * 180.0 / math.Pi
			if turnDeg >= 52.0 {
				// Distinguish gentle curved 撇/捺 from true sharp corner 折
				if turnDeg >= 68.0 || straightness < 0.80 {
					return 'z', fallbackLinearStroke(dx, dy)
				}
			}
		}
	}

	// Linear / gently curved stroke angle in degrees (screen coords: +x right, +y down)
	angle := math.Atan2(dy, dx) * 180.0 / math.Pi
	switch {
	case angle >= -35 && angle <= 26:
		// Horizontal (横) or upward-right tick (提)
		if angle > 16 {
			return 'h', 'n'
		}
		return 'h', 'z'
	case angle > 26 && angle < 65:
		// Down-right (捺 / 长点)
		return 'n', 'h'
	case angle >= 65 && angle <= 112:
		// Vertical down (竖)
		if angle > 98 {
			return 's', 'p'
		}
		return 's', 'z'
	case angle > 112 && angle <= 178:
		// Down-left (撇)
		return 'p', 's'
	default:
		return 'z', 'h'
	}
}

func fallbackLinearStroke(dx, dy float64) byte {
	angle := math.Atan2(dy, dx) * 180.0 / math.Pi
	switch {
	case angle >= -35 && angle <= 26:
		return 'h'
	case angle > 26 && angle < 65:
		return 'n'
	case angle >= 65 && angle <= 112:
		return 's'
	case angle > 112 && angle <= 178:
		return 'p'
	default:
		return 'z'
	}
}

// geometricBoost applies light spatial disambiguation for classic confusable characters
// (e.g., 一 vs 二 vs 三, 十 vs 厂, 人 vs 八, 口 vs 日, 大 vs 天).
func geometricBoost(ch string, strokes []Stroke, minX, minY, boxW, boxH float64) float64 {
	aspect := boxW / math.Max(boxH, 1.0)
	switch ch {
	case "一":
		if len(strokes) == 1 && aspect > 2.2 {
			return 18.0
		}
	case "人":
		if len(strokes) == 2 {
			// In 人, strokes touch/join near top or middle; in 八 they stay separated at top
			s0, s1 := strokes[0], strokes[1]
			startDist := math.Hypot(s0[0].X-s1[0].X, s0[0].Y-s1[0].Y) / math.Max(boxW, 1)
			if startDist < 0.45 {
				return 12.0
			}
		}
	case "八":
		if len(strokes) == 2 {
			s0, s1 := strokes[0], strokes[1]
			startDist := math.Hypot(s0[0].X-s1[0].X, s0[0].Y-s1[0].Y) / math.Max(boxW, 1)
			if startDist >= 0.35 {
				return 10.0
			}
		}
	case "十":
		if len(strokes) == 2 {
			// Horizontal crosses middle of vertical
			s0, s1 := strokes[0], strokes[1]
			hY := (s0[0].Y + s0[len(s0)-1].Y) * 0.5
			vTop := math.Min(s1[0].Y, s1[len(s1)-1].Y)
			vBot := math.Max(s1[0].Y, s1[len(s1)-1].Y)
			if hY > vTop+boxH*0.15 && hY < vBot-boxH*0.15 {
				return 14.0
			}
		}
	case "口":
		if len(strokes) == 3 && aspect > 0.65 && aspect < 1.6 {
			return 10.0
		}
	}
	return 0
}

func strokeSeqDistance(primary, secondary []byte, target string) float64 {
	m := len(primary)
	n := len(target)
	dp := make([][]float64, m+1)
	for i := range dp {
		dp[i] = make([]float64, n+1)
		dp[i][0] = float64(i) * 1.1
	}
	for j := 0; j <= n; j++ {
		dp[0][j] = float64(j) * 1.1
	}
	for i := 1; i <= m; i++ {
		for j := 1; j <= n; j++ {
			cost := 1.0
			if primary[i-1] == target[j-1] {
				cost = 0.0
			} else if secondary[i-1] == target[j-1] {
				cost = 0.35 // Mild penalty when secondary classification matches
			}
			dp[i][j] = math.Min(
				dp[i-1][j-1]+cost,
				math.Min(dp[i-1][j]+1.1, dp[i][j-1]+1.1),
			)
		}
	}
	return dp[m][n]
}

func strokeBag(seq string) [5]int {
	var b [5]int
	for i := 0; i < len(seq); i++ {
		switch seq[i] {
		case 'h':
			b[0]++
		case 's':
			b[1]++
		case 'p':
			b[2]++
		case 'n':
			b[3]++
		case 'z':
			b[4]++
		}
	}
	return b
}

func bagDistance(a, b [5]int) int {
	d := 0
	for i := 0; i < 5; i++ {
		diff := a[i] - b[i]
		if diff < 0 {
			diff = -diff
		}
		d += diff
	}
	return d / 2
}

func resampleStroke(st Stroke, n int) []Point {
	if len(st) <= 1 || n <= 1 {
		return st
	}
	total := 0.0
	for i := 1; i < len(st); i++ {
		total += math.Hypot(st[i].X-st[i-1].X, st[i].Y-st[i-1].Y)
	}
	if total < 1e-6 {
		out := make([]Point, n)
		for i := range out {
			out[i] = st[0]
		}
		return out
	}

	step := total / float64(n-1)
	out := make([]Point, 0, n)
	out = append(out, st[0])
	acc := 0.0
	pts := append([]Point(nil), st...)

	for i := 1; i < len(pts); i++ {
		d := math.Hypot(pts[i].X-pts[i-1].X, pts[i].Y-pts[i-1].Y)
		if acc+d >= step && d > 1e-9 {
			t := (step - acc) / d
			nx := pts[i-1].X + t*(pts[i].X-pts[i-1].X)
			ny := pts[i-1].Y + t*(pts[i].Y-pts[i-1].Y)
			np := Point{X: nx, Y: ny}
			out = append(out, np)
			pts[i-1] = np
			i--
			acc = 0
			if len(out) >= n {
				break
			}
		} else {
			acc += d
		}
	}
	for len(out) < n {
		out = append(out, st[len(st)-1])
	}
	return out
}

func pointLineDist(p, a, b Point) float64 {
	dx := b.X - a.X
	dy := b.Y - a.Y
	denom := math.Hypot(dx, dy)
	if denom < 1e-6 {
		return math.Hypot(p.X-a.X, p.Y-a.Y)
	}
	return math.Abs(dy*p.X-dx*p.Y+b.X*a.Y-b.Y*a.X) / denom
}
