#pragma once

#include <algorithm>
#include <cmath>

namespace jovqo_dpi {

constexpr int kBaseDpi = 96;
constexpr int kMinDpi = 72;
constexpr int kMaxDpi = 480;

struct DpiMetrics {
    int dpi = kBaseDpi;

    static DpiMetrics FromDpi(int rawDpi) {
        DpiMetrics m;
        if (rawDpi <= 0) {
            m.dpi = kBaseDpi;
        } else {
            m.dpi = std::max(kMinDpi, std::min(kMaxDpi, rawDpi));
        }
        return m;
    }

    double Scale() const {
        return static_cast<double>(dpi) / static_cast<double>(kBaseDpi);
    }

    int ScaleInt(int dip) const {
        return static_cast<int>(std::lround(static_cast<double>(dip) * Scale()));
    }

    float ScaleFloat(float dip) const {
        return static_cast<float>(static_cast<double>(dip) * Scale());
    }

    double ScaleDouble(double dip) const {
        return dip * Scale();
    }
};

struct WindowPlacement {
    int x = 0;
    int y = 0;
    bool flippedAbove = false;
};

// Computes DPI-scaled candidate window placement clamped cleanly inside the
// active monitor's work area (supporting multi-monitor negative coordinates
// and mixed Per-Monitor V2 DPI scaling).
inline WindowPlacement ClampCandidateWindowPos(
    int anchorX,
    int anchorY,
    int caretTop,
    int totalW,
    int totalH,
    int shadowPad,
    int workLeft,
    int workTop,
    int workRight,
    int workBottom,
    const DpiMetrics &dpi) {

    const int margin = std::max(2, dpi.ScaleInt(4));
    const int caretGap = std::max(3, dpi.ScaleInt(6));

    int dstX = anchorX - shadowPad;
    int dstY = anchorY + caretGap - shadowPad;
    bool flipped = false;

    if (dstX + totalW > workRight - margin) {
        dstX = workRight - totalW - margin;
    }
    if (dstX < workLeft + margin) {
        dstX = workLeft + margin;
    }
    if (dstY + totalH > workBottom - margin) {
        dstY = caretTop - totalH + shadowPad - margin;
        flipped = true;
    }
    if (dstY < workTop + margin) {
        dstY = workTop + margin;
    }

    return WindowPlacement{dstX, dstY, flipped};
}

} // namespace jovqo_dpi
