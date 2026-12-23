#pragma once

#include <windows.h>
#include <functional>
#include <vector>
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

private:
    static LRESULT CALLBACK WndProc(HWND hwnd, UINT msg, WPARAM wp, LPARAM lp);
    void HandleClick(int x, int y);

    struct ItemHitBox {
        RECT rc;
        int localIndex;
    };

    HWND hwnd_ = nullptr;
    ULONG_PTR gdipToken_ = 0;
    std::vector<ItemHitBox> hitBoxes_;
    std::function<void(int)> onSelect_;
};
