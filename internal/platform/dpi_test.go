package platform

import "testing"

func TestDPIMetricsScalingAcrossStandardScales(t *testing.T) {
	cases := []struct {
		rawDPI    int
		wantDPI   int
		wantScale float64
		wantPad   int
		wantFont  float64
	}{
		{0, 96, 1.0, 14, 20.0},
		{96, 96, 1.0, 14, 20.0},
		{120, 120, 1.25, 18, 25.0},
		{144, 144, 1.5, 21, 30.0},
		{168, 168, 1.75, 25, 35.0},
		{192, 192, 2.0, 28, 40.0},
		{240, 240, 2.5, 35, 50.0},
		{288, 288, 3.0, 42, 60.0},
		{999, 480, 5.0, 70, 100.0},
		{10, 72, 0.75, 11, 15.0},
	}
	for _, tc := range cases {
		lay := ComputeCandidateLayout(tc.rawDPI, 20, 16)
		if lay.DPI != tc.wantDPI {
			t.Errorf("rawDPI=%d: got DPI=%d, want %d", tc.rawDPI, lay.DPI, tc.wantDPI)
		}
		if lay.Scale != tc.wantScale {
			t.Errorf("rawDPI=%d: got scale=%v, want %v", tc.rawDPI, lay.Scale, tc.wantScale)
		}
		if lay.ShadowPad != tc.wantPad {
			t.Errorf("rawDPI=%d: got shadowPad=%d, want %d", tc.rawDPI, lay.ShadowPad, tc.wantPad)
		}
		if lay.FontPx != tc.wantFont {
			t.Errorf("rawDPI=%d: got fontPx=%v, want %v", tc.rawDPI, lay.FontPx, tc.wantFont)
		}
	}
}

func TestClampCandidateWindowPosMultiMonitorAndHiDPI(t *testing.T) {
	// Secondary 4K monitor to the left (negative X) at 200% DPI (192)
	work := Rect{Left: -3840, Top: 0, Right: 0, Bottom: 2100}
	lay := ComputeCandidateLayout(192, 20, 16)
	totalW, totalH := 900, 180

	// Near right edge & bottom edge -> must clamp inside work area and flip above caret
	caret := Rect{Left: -200, Top: 2010, Right: -198, Bottom: 2040}
	pos := ClampCandidateWindowPos(caret, totalW, totalH, lay.ShadowPad, work, 192)
	if !pos.FlippedAbove {
		t.Fatalf("expected window to flip above caret near bottom edge: %+v", pos)
	}
	if pos.X < work.Left || pos.X+totalW > work.Right {
		t.Fatalf("window X out of secondary monitor bounds: pos=%+v work=%+v", pos, work)
	}
	if pos.Y < work.Top || pos.Y+totalH > work.Bottom {
		t.Fatalf("window Y out of secondary monitor bounds: pos=%+v work=%+v", pos, work)
	}

	// Normal position inside primary 150% DPI monitor -> stays below caret
	primary := Rect{Left: 0, Top: 0, Right: 2560, Bottom: 1400}
	normalCaret := Rect{Left: 500, Top: 400, Right: 502, Bottom: 430}
	pos2 := ClampCandidateWindowPos(normalCaret, 600, 140, 21, primary, 144)
	if pos2.FlippedAbove {
		t.Fatalf("unexpected flip on roomy monitor: %+v", pos2)
	}
	if pos2.Y <= normalCaret.Top {
		t.Fatalf("expected candidate below caret, got %+v", pos2)
	}
}
