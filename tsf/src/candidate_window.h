#pragma once

#include <windows.h>
#include <functional>
#include <vector>
#include "dpi_scale.h"
#include "ipc_client.h"

class CJovqoCandidateWindow {
public:
    CJovqoCandidateWindow();
    ~CJovqoCandidateWindow();

    bool Create();
    void Destroy();
    void Hide();
    void ShowAndRender(
        const JovqoQueryResp &resp,
        int page,
        int selectedIndex,
        const RECT &caretRect,
        std::function<void(int)> onSelectCallback);

    HWND Handle() const { return hwnd_; }
    int CurrentDpi() const { return currentDpi_; }

private:
    static LRESULT CALLBACK WndProc(HWND hwnd, UINT msg, WPARAM wp, LPARAM lp);
    static int QueryMonitorDpi(HMONITOR hMon, HWND hwnd, HDC fallbackDC);
    void HandleClick(int x, int y);
    void OnDpiChanged(int newDpi);

    struct ItemHitBox {
        RECT rc;
        int localIndex;
    };

    HWND hwnd_ = nullptr;
    ULONG_PTR gdipToken_ = 0;
    int currentDpi_ = jovqo_dpi::kBaseDpi;
    bool hasLastState_ = false;
    JovqoQueryResp lastResp_;
    int lastPage_ = 0;
    int lastSelectedIndex_ = 0;
    RECT lastCaretRect_ = {};
    std::vector<ItemHitBox> hitBoxes_;
    std::function<void(int)> onSelect_;
};
