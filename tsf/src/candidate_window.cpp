#include "tsf_defs.h"
#include "candidate_window.h"

#include <gdiplus.h>
#include <algorithm>
#include <cmath>
#include <cstdio>
#include <cstring>

namespace {

const WCHAR kCandWndClass[] = L"JOVQO_TSF_CANDIDATE_WND";

inline BYTE ClampByte(double v) {
    if (v <= 0.0) return 0;
    if (v >= 255.0) return 255;
    return static_cast<BYTE>(v);
}

inline void SetPremul(BYTE *px, int stride, int x, int y, BYTE r, BYTE g, BYTE b, BYTE a) {
    int idx = (y * stride + x) * 4;
    double af = a / 255.0;
    px[idx + 0] = static_cast<BYTE>(b * af);
    px[idx + 1] = static_cast<BYTE>(g * af);
    px[idx + 2] = static_cast<BYTE>(r * af);
    px[idx + 3] = a;
}

inline void BlendPixel(BYTE *px, int stride, int x, int y, BYTE sr, BYTE sg, BYTE sb, BYTE sa) {
    int idx = (y * stride + x) * 4;
    double a = sa / 255.0;
    double inv = 1.0 - a;
    px[idx + 0] = ClampByte(sb * a + px[idx + 0] * inv);
    px[idx + 1] = ClampByte(sg * a + px[idx + 1] * inv);
    px[idx + 2] = ClampByte(sr * a + px[idx + 2] * inv);
    double outA = a + (px[idx + 3] / 255.0) * inv;
    px[idx + 3] = ClampByte(outA * 255.0);
}

void PaintLiquidGlassCard(BYTE *px, int w, int h, int pad, int cw, int ch, double radius, double opacity, const std::wstring &preset) {
    double cx = pad + cw * 0.5;
    double cy = pad + ch * 0.5;
    double hx = cw * 0.5 - radius;
    double hy = ch * 0.5 - radius;
    double baseAlpha = std::max(140.0, std::min(248.0, opacity * 255.0));

    double topR = 11.0, topG = 42.0, topB = 31.0;
    double botR = 6.0, botG = 22.0, botB = 17.0;
    if (preset == L"obsidian_pine_gold") {
        topR = 7.0; topG = 24.0; topB = 18.0;
        botR = 4.0; botG = 12.0; botB = 9.0;
    } else if (preset == L"mist_pine_gold") {
        topR = 22.0; topG = 62.0; topB = 48.0;
        botR = 12.0; botG = 36.0; botB = 28.0;
    }

    for (int y = 0; y < h; ++y) {
        for (int x = 0; x < w; ++x) {
            double dx = std::fabs(x - cx) - hx;
            double dy = std::fabs(y - cy) - hy;
            double dist = std::hypot(std::max(dx, 0.0), std::max(dy, 0.0)) + std::min(std::max(dx, dy), 0.0) - radius;

            if (dist > 0.75) {
                double sdx = std::fabs(x - cx) - hx;
                double sdy = std::fabs(y - (cy + 3.0)) - hy;
                double sdist = std::hypot(std::max(sdx, 0.0), std::max(sdy, 0.0)) + std::min(std::max(sdx, sdy), 0.0) - radius;
                if (sdist > 0.0 && sdist < static_cast<double>(pad)) {
                    double t = 1.0 - sdist / static_cast<double>(pad);
                    SetPremul(px, w, x, y, 2, 10, 7, static_cast<BYTE>(t * t * 95.0));
                }
                continue;
            }

            double cov = (dist > -0.75) ? std::max(0.0, std::min(1.0, 0.5 - dist / 1.5)) : 1.0;
            double ty = std::max(0.0, std::min(1.0, static_cast<double>(y - pad) / static_cast<double>(ch)));
            double tx = std::max(0.0, std::min(1.0, static_cast<double>(x - pad) / static_cast<double>(cw)));

            double r = topR * (1.0 - ty) + botR * ty;
            double g = topG * (1.0 - ty) + botG * ty;
            double b = topB * (1.0 - ty) + botB * ty;
            double a = baseAlpha;

            if (ty < 0.34) {
                double sheen = (1.0 - ty / 0.34) * (1.0 - std::fabs(tx - 0.35) * 0.7) * 26.0;
                r += sheen * 0.9;
                g += sheen * 1.15;
                b += sheen * 1.0;
            }

            if (dist > -1.75) {
                double goldMix = 0.5 + 0.5 * std::sin((tx + ty) * 3.1415926);
                double gr = 196.0 + 48.0 * goldMix;
                double gg = 156.0 + 58.0 * goldMix;
                double gb = 46.0 + 68.0 * goldMix;
                double edgeMix = std::max(0.0, std::min(1.0, (dist + 1.75) / 1.25));
                r = r * (1.0 - edgeMix) + gr * edgeMix;
                g = g * (1.0 - edgeMix) + gg * edgeMix;
                b = b * (1.0 - edgeMix) + gb * edgeMix;
                a = a * (1.0 - edgeMix) + 235.0 * edgeMix;
            }

            SetPremul(px, w, x, y, ClampByte(r), ClampByte(g), ClampByte(b), ClampByte(a * cov));
        }
    }
}

void FillGoldPill(BYTE *px, int bufW, int bufH, int x0, int y0, int pw, int ph, double rad) {
    double cx = x0 + pw * 0.5;
    double cy = y0 + ph * 0.5;
    double hx = pw * 0.5 - rad;
    double hy = ph * 0.5 - rad;
    int yMin = std::max(0, y0 - 1), yMax = std::min(bufH, y0 + ph + 1);
    int xMin = std::max(0, x0 - 1), xMax = std::min(bufW, x0 + pw + 1);
    for (int y = yMin; y < yMax; ++y) {
        for (int x = xMin; x < xMax; ++x) {
            double dx = std::fabs(x - cx) - hx;
            double dy = std::fabs(y - cy) - hy;
            double d = std::hypot(std::max(dx, 0.0), std::max(dy, 0.0)) + std::min(std::max(dx, dy), 0.0) - rad;
            if (d > 0.6) continue;
            double cov = (d > -0.6) ? std::max(0.0, std::min(1.0, 0.5 - d / 1.2)) : 1.0;
            if (d > -1.25) {
                BlendPixel(px, bufW, x, y, 244, 218, 134, static_cast<BYTE>(185 * cov));
            } else {
                BlendPixel(px, bufW, x, y, 212, 175, 55, static_cast<BYTE>(68 * cov));
            }
        }
    }
}

} // namespace

CJovqoCandidateWindow::CJovqoCandidateWindow() {
    Gdiplus::GdiplusStartupInput si;
    Gdiplus::GdiplusStartup(&gdipToken_, &si, nullptr);
}

CJovqoCandidateWindow::~CJovqoCandidateWindow() {
    Destroy();
    if (gdipToken_) {
        Gdiplus::GdiplusShutdown(gdipToken_);
        gdipToken_ = 0;
    }
}

bool CJovqoCandidateWindow::Create() {
    if (hwnd_) return true;

    WNDCLASSEXW wc = {};
    wc.cbSize = sizeof(wc);
    wc.lpfnWndProc = WndProc;
    wc.hInstance = g_hInst;
    wc.hCursor = LoadCursorW(nullptr, IDC_ARROW);
    wc.lpszClassName = kCandWndClass;
    RegisterClassExW(&wc);

    hwnd_ = CreateWindowExW(
        WS_EX_LAYERED | WS_EX_TOPMOST | WS_EX_NOACTIVATE | WS_EX_TOOLWINDOW,
        kCandWndClass,
        L"",
        WS_POPUP,
        0, 0, 320, 96,
        nullptr, nullptr, g_hInst, this);
    return hwnd_ != nullptr;
}

void CJovqoCandidateWindow::Destroy() {
    if (hwnd_) {
        DestroyWindow(hwnd_);
        hwnd_ = nullptr;
    }
}

void CJovqoCandidateWindow::Hide() {
    if (hwnd_) {
        ShowWindow(hwnd_, SW_HIDE);
    }
    hitBoxes_.clear();
}

LRESULT CALLBACK CJovqoCandidateWindow::WndProc(HWND hwnd, UINT msg, WPARAM wp, LPARAM lp) {
    if (msg == WM_NCCREATE) {
        auto *cs = reinterpret_cast<CREATESTRUCTW *>(lp);
        SetWindowLongPtrW(hwnd, GWLP_USERDATA, reinterpret_cast<LONG_PTR>(cs->lpCreateParams));
        return TRUE;
    }
    auto *self = reinterpret_cast<CJovqoCandidateWindow *>(GetWindowLongPtrW(hwnd, GWLP_USERDATA));
    if (msg == WM_MOUSEACTIVATE) {
        return MA_NOACTIVATE; // Never steal focus from the TSF host application!
    }
    if (msg == WM_LBUTTONUP && self) {
        int x = static_cast<short>(LOWORD(lp));
        int y = static_cast<short>(HIWORD(lp));
        self->HandleClick(x, y);
        return 0;
    }
    return DefWindowProcW(hwnd, msg, wp, lp);
}

void CJovqoCandidateWindow::HandleClick(int x, int y) {
    POINT pt = {x, y};
    for (const auto &hb : hitBoxes_) {
        if (PtInRect(&hb.rc, pt)) {
            if (onSelect_) onSelect_(hb.localIndex);
            return;
        }
    }
}

void CJovqoCandidateWindow::ShowAndRender(
    const JovqoQueryResp &resp,
    int page,
    int selectedIndex,
    const RECT &caretRect,
    std::function<void(int)> onSelectCallback) {

    if (!Create()) return;
    if (resp.displayCode.empty() || resp.candidates.empty()) {
        Hide();
        return;
    }

    onSelect_ = std::move(onSelectCallback);
    hitBoxes_.clear();

    int pageSize = std::max(5, std::min(9, resp.candidateCount));
    int total = static_cast<int>(resp.candidates.size());
    int totalPages = std::max(1, (total + pageSize - 1) / pageSize);
    if (page < 0) page = 0;
    if (page >= totalPages) page = totalPages - 1;
    int start = page * pageSize;
    int end = std::min(total, start + pageSize);

    float fontSize = static_cast<float>(std::max(13, std::min(22, resp.fontSize)));
    const int shadowPad = 14;
    const int innerPadX = 16;
    const int headerH = 34;

    int cardW = 0, cardH = 0;
    if (resp.verticalLayout) {
        cardW = 280;
        for (int i = start; i < end; ++i) {
            int est = static_cast<int>(resp.candidates[i].text.size()) * static_cast<int>(fontSize + 2) + 120;
            cardW = std::max(cardW, est);
        }
        cardW = std::min(cardW, 460);
        int rowH = static_cast<int>(fontSize) + 18;
        cardH = headerH + 12 + std::max(1, end - start) * rowH + 10;
    } else {
        int rowW = innerPadX * 2;
        for (int i = start; i < end; ++i) {
            const auto &c = resp.candidates[i];
            int w = static_cast<int>(c.text.size()) * static_cast<int>(fontSize + 2) + 46;
            if (!c.badge.empty()) w += static_cast<int>(c.badge.size()) * 13 + 14;
            rowW += w;
        }
        int minW = static_cast<int>(resp.displayCode.size()) * 11 + 210;
        cardW = std::min(780, std::max(minW, rowW));
        cardH = headerH + static_cast<int>(fontSize) + 32;
    }

    int totalW = cardW + shadowPad * 2;
    int totalH = cardH + shadowPad * 2;

    HDC screenDC = GetDC(nullptr);
    HDC memDC = CreateCompatibleDC(screenDC);

    BITMAPINFO bi = {};
    bi.bmiHeader.biSize = sizeof(BITMAPINFOHEADER);
    bi.bmiHeader.biWidth = totalW;
    bi.bmiHeader.biHeight = -totalH;
    bi.bmiHeader.biPlanes = 1;
    bi.bmiHeader.biBitCount = 32;
    bi.bmiHeader.biCompression = BI_RGB;

    void *bits = nullptr;
    HBITMAP hBmp = CreateDIBSection(memDC, &bi, DIB_RGB_COLORS, &bits, nullptr, 0);
    if (!hBmp || !bits) {
        DeleteDC(memDC);
        ReleaseDC(nullptr, screenDC);
        return;
    }
    HGDIOBJ oldBmp = SelectObject(memDC, hBmp);
    BYTE *pixels = static_cast<BYTE *>(bits);
    std::memset(pixels, 0, static_cast<size_t>(totalW * totalH * 4));

    double rad = std::max(8.0, std::min(22.0, static_cast<double>(resp.borderRadius)));
    PaintLiquidGlassCard(pixels, totalW, totalH, shadowPad, cardW, cardH, rad, resp.glassOpacity, resp.preset);

    int sepY = shadowPad + headerH;
    for (int x = shadowPad + 14; x < shadowPad + cardW - 14; ++x) {
        BlendPixel(pixels, totalW, x, sepY, 212, 175, 55, 58);
    }

    {
        Gdiplus::Graphics gfx(memDC);
        gfx.SetSmoothingMode(Gdiplus::SmoothingModeAntiAlias);
        gfx.SetTextRenderingHint(Gdiplus::TextRenderingHintAntiAliasGridFit);

        Gdiplus::FontFamily ff(L"Microsoft YaHei UI");
        Gdiplus::Font headerFont(&ff, 13.0f, Gdiplus::FontStyleBold, Gdiplus::UnitPixel);
        Gdiplus::Font pagerFont(&ff, 11.5f, Gdiplus::FontStyleRegular, Gdiplus::UnitPixel);
        Gdiplus::Font candFont(&ff, fontSize, Gdiplus::FontStyleRegular, Gdiplus::UnitPixel);

        Gdiplus::SolidBrush goldBrush(Gdiplus::Color(255, 242, 214, 128));
        Gdiplus::SolidBrush mutedBrush(Gdiplus::Color(210, 157, 196, 181));
        Gdiplus::SolidBrush textBrush(Gdiplus::Color(255, 234, 246, 241));
        Gdiplus::SolidBrush activeBrush(Gdiplus::Color(255, 255, 246, 208));

        std::wstring modeTag = resp.privacyMode ? L"隐私" : (resp.modeLabel.empty() ? L"拼音" : resp.modeLabel);
        std::wstring hdr = L"JOVQO·" + modeTag + L"  " + resp.displayCode;
        Gdiplus::RectF hdrRc(static_cast<float>(shadowPad + innerPadX), static_cast<float>(shadowPad + 8),
                             static_cast<float>(cardW - 86), 24.0f);
        gfx.DrawString(hdr.c_str(), -1, &headerFont, hdrRc, nullptr, &goldBrush);

        if (totalPages > 1) {
            WCHAR pgBuf[32];
            wsprintfW(pgBuf, L"%d/%d", page + 1, totalPages);
            Gdiplus::RectF pgRc(static_cast<float>(shadowPad + cardW - 60), static_cast<float>(shadowPad + 9), 50.0f, 20.0f);
            gfx.DrawString(pgBuf, -1, &pagerFont, pgRc, nullptr, &mutedBrush);
        }

        if (resp.verticalLayout) {
            int rowH = static_cast<int>(fontSize) + 18;
            for (int i = start; i < end; ++i) {
                int local = i - start;
                const auto &c = resp.candidates[i];
                int ry = shadowPad + headerH + 6 + local * rowH;
                RECT hit = {shadowPad + 8, ry, shadowPad + cardW - 8, ry + rowH - 3};
                hitBoxes_.push_back({hit, local});
                if (local == selectedIndex) {
                    gfx.Flush(Gdiplus::FlushIntentionSync);
                    FillGoldPill(pixels, totalW, totalH, hit.left, hit.top, hit.right - hit.left, hit.bottom - hit.top, 9.0);
                }
                WCHAR num[16];
                wsprintfW(num, L"%d. ", local + 1);
                std::wstring line = std::wstring(num) + c.text;
                if (!c.badge.empty()) line += L" [" + c.badge + L"]";
                Gdiplus::RectF rc(static_cast<float>(shadowPad + innerPadX), static_cast<float>(ry + 4),
                                  static_cast<float>(cardW - 32), static_cast<float>(rowH));
                gfx.DrawString(line.c_str(), -1, &candFont, rc, nullptr, local == selectedIndex ? &activeBrush : &textBrush);
            }
        } else {
            int curX = shadowPad + innerPadX;
            int rowY = shadowPad + headerH + 8;
            int rowH = static_cast<int>(fontSize) + 16;
            for (int i = start; i < end; ++i) {
                int local = i - start;
                const auto &c = resp.candidates[i];
                WCHAR num[16];
                wsprintfW(num, L"%d.", local + 1);
                std::wstring item = std::wstring(num) + c.text;
                if (!c.badge.empty()) item += L"·" + c.badge;

                Gdiplus::RectF layout(0, 0, 500, static_cast<float>(rowH));
                Gdiplus::RectF measured;
                gfx.MeasureString(item.c_str(), -1, &candFont, layout, &measured);
                int itemW = static_cast<int>(std::ceil(measured.Width)) + 14;
                if (curX + itemW > shadowPad + cardW - 8) break;

                RECT hit = {curX - 5, rowY - 2, curX + itemW - 2, rowY + rowH - 2};
                hitBoxes_.push_back({hit, local});
                if (local == selectedIndex) {
                    gfx.Flush(Gdiplus::FlushIntentionSync);
                    FillGoldPill(pixels, totalW, totalH, hit.left, hit.top, hit.right - hit.left, hit.bottom - hit.top, 9.0);
                }
                Gdiplus::RectF drawRc(static_cast<float>(curX), static_cast<float>(rowY + 2),
                                      static_cast<float>(itemW + 10), static_cast<float>(rowH));
                gfx.DrawString(item.c_str(), -1, &candFont, drawRc, nullptr, local == selectedIndex ? &activeBrush : &textBrush);
                curX += itemW + 8;
            }
        }
    }

    // Clamp position cleanly to monitor work area where caret lives
    POINT anchor = {caretRect.left, caretRect.bottom};
    if (anchor.x == 0 && anchor.y == 0) {
        GetCursorPos(&anchor);
    }
    HMONITOR hMon = MonitorFromPoint(anchor, MONITOR_DEFAULTTONEAREST);
    MONITORINFO mi = {};
    mi.cbSize = sizeof(mi);
    RECT work = {0, 0, GetSystemMetrics(SM_CXSCREEN), GetSystemMetrics(SM_CYSCREEN)};
    if (GetMonitorInfoW(hMon, &mi)) {
        work = mi.rcWork;
    }

    int dstX = anchor.x - shadowPad;
    int dstY = anchor.y + 6 - shadowPad;
    if (dstX + totalW > work.right - 4) dstX = work.right - totalW - 4;
    if (dstX < work.left + 4) dstX = work.left + 4;
    if (dstY + totalH > work.bottom - 4) {
        dstY = caretRect.top - totalH + shadowPad - 4;
    }
    if (dstY < work.top + 4) dstY = work.top + 4;

    POINT ptDst = {dstX, dstY};
    SIZE sz = {totalW, totalH};
    POINT ptSrc = {0, 0};
    BLENDFUNCTION bf = {};
    bf.BlendOp = AC_SRC_OVER;
    bf.SourceConstantAlpha = 255;
    bf.AlphaFormat = AC_SRC_ALPHA;

    ShowWindow(hwnd_, SW_SHOWNOACTIVATE);
    UpdateLayeredWindow(hwnd_, screenDC, &ptDst, &sz, memDC, &ptSrc, 0, &bf, ULW_ALPHA);

    SelectObject(memDC, oldBmp);
    DeleteObject(hBmp);
    DeleteDC(memDC);
    ReleaseDC(nullptr, screenDC);
}
