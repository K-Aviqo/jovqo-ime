#include "../src/dpi_scale.h"

#include <cassert>
#include <cmath>
#include <iostream>

int main() {
    using namespace jovqo_dpi;

    // 1. Standard DPI scale factors (96/120/144/168/192/240/288)
    assert(DpiMetrics::FromDpi(0).dpi == 96);
    assert(DpiMetrics::FromDpi(96).ScaleInt(14) == 14);
    assert(DpiMetrics::FromDpi(120).ScaleInt(14) == 18);
    assert(DpiMetrics::FromDpi(144).ScaleInt(14) == 21);
    assert(DpiMetrics::FromDpi(192).ScaleInt(14) == 28);
    assert(DpiMetrics::FromDpi(240).ScaleInt(14) == 35);
    assert(DpiMetrics::FromDpi(288).ScaleInt(14) == 42);
    assert(DpiMetrics::FromDpi(999).dpi == kMaxDpi);
    assert(DpiMetrics::FromDpi(10).dpi == kMinDpi);

    // 2. Multi-monitor negative coordinate work area at 200% DPI (192)
    auto dpi200 = DpiMetrics::FromDpi(192);
    int pad = dpi200.ScaleInt(14); // 28
    int totalW = 900, totalH = 180;
    auto placed = ClampCandidateWindowPos(
        -200, 2040, 2010,
        totalW, totalH, pad,
        -3840, 0, 0, 2100,
        dpi200);
    assert(placed.flippedAbove);
    assert(placed.x >= -3840 && placed.x + totalW <= 0);
    assert(placed.y >= 0 && placed.y + totalH <= 2100);

    // 3. Primary 150% DPI monitor roomy caret -> stays below caret
    auto dpi150 = DpiMetrics::FromDpi(144);
    auto placed2 = ClampCandidateWindowPos(
        500, 430, 400,
        600, 140, dpi150.ScaleInt(14),
        0, 0, 2560, 1400,
        dpi150);
    assert(!placed2.flippedAbove);
    assert(placed2.y > 400);

    std::cout << "TSF C++ High-DPI tests: ALL PASS" << std::endl;
    return 0;
}
