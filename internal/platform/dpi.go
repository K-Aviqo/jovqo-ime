package platform

import "math"

const (
	BaseDPI = 96
	MinDPI  = 72
	MaxDPI  = 480
)

// DPIMetrics encapsulates Per-Monitor V2 DPI scaling aligned with tsf/src/dpi_scale.h.
type DPIMetrics struct {
	DPI   int     `json:"dpi"`
	Scale float64 `json:"scale"`
}

// NewDPIMetrics clamps rawDPI into [72, 480] (defaulting <=0 to 96).
func NewDPIMetrics(rawDPI int) DPIMetrics {
	dpi := rawDPI
	if dpi <= 0 {
		dpi = BaseDPI
	} else if dpi < MinDPI {
		dpi = MinDPI
	} else if dpi > MaxDPI {
		dpi = MaxDPI
	}
	return DPIMetrics{
		DPI:   dpi,
		Scale: float64(dpi) / float64(BaseDPI),
	}
}

// ScaleInt converts device-independent pixels (96 DPI) to physical pixels.
func (d DPIMetrics) ScaleInt(dip int) int {
	return int(math.Round(float64(dip) * d.Scale))
}

// ScaleFloat converts device-independent float units to physical pixels.
func (d DPIMetrics) ScaleFloat(dip float64) float64 {
	return dip * d.Scale
}

// Rect describes an axis-aligned screen rectangle in physical pixels.
type Rect struct {
	Left   int `json:"left"`
	Top    int `json:"top"`
	Right  int `json:"right"`
	Bottom int `json:"bottom"`
}

// CandidateLayoutMetrics represents DPI-scaled geometry of the candidate bar.
type CandidateLayoutMetrics struct {
	DPI          int     `json:"dpi"`
	Scale        float64 `json:"scale"`
	FontPx       float64 `json:"font_px"`
	HeaderFontPx float64 `json:"header_font_px"`
	PagerFontPx  float64 `json:"pager_font_px"`
	ShadowPad    int     `json:"shadow_pad"`
	InnerPadX    int     `json:"inner_pad_x"`
	HeaderHeight int     `json:"header_height"`
	RowHeight    int     `json:"row_height"`
	BorderRadius float64 `json:"border_radius"`
}

// ComputeCandidateLayout calculates physical pixel metrics for a given DPI and user theme sizes.
func ComputeCandidateLayout(rawDPI, fontSizeDip, borderRadiusDip int) CandidateLayoutMetrics {
	m := NewDPIMetrics(rawDPI)
	if fontSizeDip < 13 {
		fontSizeDip = 13
	} else if fontSizeDip > 22 {
		fontSizeDip = 22
	}
	if borderRadiusDip < 8 {
		borderRadiusDip = 8
	} else if borderRadiusDip > 22 {
		borderRadiusDip = 22
	}
	return CandidateLayoutMetrics{
		DPI:          m.DPI,
		Scale:        m.Scale,
		FontPx:       m.ScaleFloat(float64(fontSizeDip)),
		HeaderFontPx: m.ScaleFloat(13.0),
		PagerFontPx:  m.ScaleFloat(11.5),
		ShadowPad:    m.ScaleInt(14),
		InnerPadX:    m.ScaleInt(16),
		HeaderHeight: m.ScaleInt(34),
		RowHeight:    m.ScaleInt(fontSizeDip + 18),
		BorderRadius: m.ScaleFloat(float64(borderRadiusDip)),
	}
}

// WindowPlacement represents the clamped candidate window origin.
type WindowPlacement struct {
	X            int  `json:"x"`
	Y            int  `json:"y"`
	FlippedAbove bool `json:"flipped_above"`
}

// ClampCandidateWindowPos mirrors jovqo_dpi::ClampCandidateWindowPos in tsf/src/dpi_scale.h.
func ClampCandidateWindowPos(caret Rect, totalW, totalH, shadowPad int, workArea Rect, rawDPI int) WindowPlacement {
	m := NewDPIMetrics(rawDPI)
	margin := m.ScaleInt(4)
	if margin < 2 {
		margin = 2
	}
	caretGap := m.ScaleInt(6)
	if caretGap < 3 {
		caretGap = 3
	}
	dstX := caret.Left - shadowPad
	dstY := caret.Bottom + caretGap - shadowPad
	flipped := false

	if dstX+totalW > workArea.Right-margin {
		dstX = workArea.Right - totalW - margin
	}
	if dstX < workArea.Left+margin {
		dstX = workArea.Left + margin
	}
	if dstY+totalH > workArea.Bottom-margin {
		dstY = caret.Top - totalH + shadowPad - margin
		flipped = true
	}
	if dstY < workArea.Top+margin {
		dstY = workArea.Top + margin
	}
	return WindowPlacement{X: dstX, Y: dstY, FlippedAbove: flipped}
}
