#include "tsf_defs.h"
#include "text_service.h"

#include <algorithm>
#include <cstring>

namespace {

const WCHAR kTimerWndClass[] = L"JOVQO_TSF_TIMER_WND";
const UINT_PTR kPollTimerId = 1001;

// ============================================================================
// TSF Display Attribute Info (subtle solid/dotted underline during composition)
// ============================================================================
class CJovqoDisplayAttributeInfo final : public ITfDisplayAttributeInfo {
public:
    CJovqoDisplayAttributeInfo() : ref_(1) {}

    STDMETHODIMP QueryInterface(REFIID riid, void **ppvObj) override {
        if (!ppvObj) return E_INVALIDARG;
        *ppvObj = nullptr;
        if (IsEqualIID(riid, IID_IUnknown) || IsEqualIID(riid, IID_ITfDisplayAttributeInfo)) {
            *ppvObj = static_cast<ITfDisplayAttributeInfo *>(this);
            AddRef();
            return S_OK;
        }
        return E_NOINTERFACE;
    }
    STDMETHODIMP_(ULONG) AddRef() override { return InterlockedIncrement(&ref_); }
    STDMETHODIMP_(ULONG) Release() override {
        LONG r = InterlockedDecrement(&ref_);
        if (r == 0) delete this;
        return r;
    }

    STDMETHODIMP GetGUID(GUID *pguid) override {
        if (!pguid) return E_INVALIDARG;
        *pguid = GUID_JovqoDisplayAttrInput;
        return S_OK;
    }
    STDMETHODIMP GetDescription(BSTR *pbstrDesc) override {
        if (!pbstrDesc) return E_INVALIDARG;
        *pbstrDesc = SysAllocString(L"JOVQO Input Composition");
        return *pbstrDesc ? S_OK : E_OUTOFMEMORY;
    }
    STDMETHODIMP GetAttributeInfo(TF_DISPLAYATTRIBUTE *pda) override {
        if (!pda) return E_INVALIDARG;
        pda->crText.type = TF_CT_NONE;
        pda->crBk.type = TF_CT_NONE;
        pda->lsStyle = TF_LS_DOT;
        pda->fBoldLine = FALSE;
        pda->crLine.type = TF_CT_COLORREF;
        pda->crLine.cr = RGB(212, 175, 55); // Signature Champagne Gold underline
        pda->bAttr = TF_ATTR_INPUT;
        return S_OK;
    }
    STDMETHODIMP SetAttributeInfo(const TF_DISPLAYATTRIBUTE *) override { return E_NOTIMPL; }
    STDMETHODIMP Reset() override { return S_OK; }

private:
    LONG ref_;
};

class CJovqoEnumDisplayAttr final : public IEnumTfDisplayAttributeInfo {
public:
    CJovqoEnumDisplayAttr() : ref_(1), idx_(0) {}

    STDMETHODIMP QueryInterface(REFIID riid, void **ppvObj) override {
        if (!ppvObj) return E_INVALIDARG;
        *ppvObj = nullptr;
        if (IsEqualIID(riid, IID_IUnknown) || IsEqualIID(riid, IID_IEnumTfDisplayAttributeInfo)) {
            *ppvObj = static_cast<IEnumTfDisplayAttributeInfo *>(this);
            AddRef();
            return S_OK;
        }
        return E_NOINTERFACE;
    }
    STDMETHODIMP_(ULONG) AddRef() override { return InterlockedIncrement(&ref_); }
    STDMETHODIMP_(ULONG) Release() override {
        LONG r = InterlockedDecrement(&ref_);
        if (r == 0) delete this;
        return r;
    }
    STDMETHODIMP Clone(IEnumTfDisplayAttributeInfo **ppEnum) override {
        if (!ppEnum) return E_INVALIDARG;
        auto *c = new CJovqoEnumDisplayAttr();
        c->idx_ = idx_;
        *ppEnum = c;
        return S_OK;
    }
    STDMETHODIMP Next(ULONG ulCount, ITfDisplayAttributeInfo **rgInfo, ULONG *pcFetched) override {
        if (pcFetched) *pcFetched = 0;
        if (ulCount == 0) return S_OK;
        if (!rgInfo) return E_INVALIDARG;
        ULONG fetched = 0;
        if (idx_ == 0 && ulCount > 0) {
            rgInfo[0] = new CJovqoDisplayAttributeInfo();
            ++idx_;
            fetched = 1;
        }
        if (pcFetched) *pcFetched = fetched;
        return (fetched == ulCount) ? S_OK : S_FALSE;
    }
    STDMETHODIMP Reset() override { idx_ = 0; return S_OK; }
    STDMETHODIMP Skip(ULONG ulCount) override {
        if (idx_ == 0 && ulCount > 0) idx_ = 1;
        return (idx_ >= 1 && ulCount > 1) ? S_FALSE : S_OK;
    }

private:
    LONG ref_;
    ULONG idx_;
};

// ============================================================================
// TSF Edit Sessions (Update Composition, Commit, Cancel, Direct Insert)
// ============================================================================
enum class EditAction { UpdateComp, CommitComp, CancelComp, DirectInsert };

class CJovqoEditSession final : public ITfEditSession {
public:
    CJovqoEditSession(CJovqoTextService *svc, ITfContext *ctx, EditAction act, std::wstring txt)
        : ref_(1), svc_(svc), ctx_(ctx), action_(act), text_(std::move(txt)) {
        svc_->AddRef();
        ctx_->AddRef();
    }
    ~CJovqoEditSession() {
        ctx_->Release();
        svc_->Release();
    }

    STDMETHODIMP QueryInterface(REFIID riid, void **ppvObj) override {
        if (!ppvObj) return E_INVALIDARG;
        *ppvObj = nullptr;
        if (IsEqualIID(riid, IID_IUnknown) || IsEqualIID(riid, IID_ITfEditSession)) {
            *ppvObj = static_cast<ITfEditSession *>(this);
            AddRef();
            return S_OK;
        }
        return E_NOINTERFACE;
    }
    STDMETHODIMP_(ULONG) AddRef() override { return InterlockedIncrement(&ref_); }
    STDMETHODIMP_(ULONG) Release() override {
        LONG r = InterlockedDecrement(&ref_);
        if (r == 0) delete this;
        return r;
    }

    STDMETHODIMP DoEditSession(TfEditCookie ec) override {
        switch (action_) {
            case EditAction::UpdateComp:
                return svc_->ExecuteUpdateComposition(ec, ctx_, text_);
            case EditAction::CommitComp:
                return svc_->ExecuteCommitComposition(ec, ctx_, text_);
            case EditAction::CancelComp:
                return svc_->ExecuteCancelComposition(ec, ctx_);
            case EditAction::DirectInsert:
                return svc_->ExecuteInsertDirect(ec, ctx_, text_);
        }
        return S_OK;
    }

private:
    LONG ref_;
    CJovqoTextService *svc_;
    ITfContext *ctx_;
    EditAction action_;
    std::wstring text_;
};

// ============================================================================
// Helper: VK to ASCII punctuation character
// ============================================================================
bool VkToPuncAscii(WPARAM vk, bool shift, char &out) {
    if (!shift) {
        switch (vk) {
            case VK_OEM_COMMA:  out = ',';  return true;
            case VK_OEM_PERIOD: out = '.';  return true;
            case VK_OEM_1:      out = ';';  return true;
            case VK_OEM_4:      out = '[';  return true;
            case VK_OEM_6:      out = ']';  return true;
            case VK_OEM_5:      out = '\\'; return true;
            case VK_OEM_7:      out = '\''; return true;
        }
    } else {
        switch (vk) {
            case '1':           out = '!'; return true;
            case '4':           out = '$'; return true;
            case '6':           out = '^'; return true;
            case '9':           out = '('; return true;
            case '0':           out = ')'; return true;
            case VK_OEM_MINUS:  out = '_'; return true;
            case VK_OEM_1:      out = ':'; return true;
            case VK_OEM_COMMA:  out = '<'; return true;
            case VK_OEM_PERIOD: out = '>'; return true;
            case VK_OEM_2:      out = '?'; return true;
            case VK_OEM_3:      out = '~'; return true;
            case VK_OEM_7:      out = '"'; return true;
        }
    }
    return false;
}

HICON CreateModeIcon(bool chinese) {
    // Load embedded JOVQO Pine-Green & Gold icon from DLL resources (icon ID 1)
    HICON h = static_cast<HICON>(LoadImageW(g_hInst, MAKEINTRESOURCEW(1), IMAGE_ICON, 16, 16, LR_DEFAULTCOLOR));
    (void)chinese;
    return h;
}

} // namespace

// ============================================================================
// Windows 10/11 Taskbar Language Bar Mode Button (GUID_LBI_INPUTMODE)
// ============================================================================
class CJovqoLangBarButton final : public IJovqoTfLangBarItemButton, public ITfSource {
public:
    explicit CJovqoLangBarButton(CJovqoTextService *svc) : ref_(1), svc_(svc), sink_(nullptr) {
        DllAddRef();
        std::memset(&info_, 0, sizeof(info_));
        info_.clsidService = CLSID_JovqoTextService;
        info_.guidItem = JOVQO_GUID_LBI_INPUTMODE;
        info_.dwStyle = TF_LBI_STYLE_BTN_BUTTON | TF_LBI_STYLE_SHOWNINTRAY;
        info_.ulSort = 0;
        lstrcpynW(info_.szDescription, L"JOVQO 中/英切换", TF_LBI_DESC_MAXLEN);
    }
    ~CJovqoLangBarButton() {
        if (sink_) sink_->Release();
        DllRelease();
    }

    STDMETHODIMP QueryInterface(REFIID riid, void **ppvObj) override {
        if (!ppvObj) return E_INVALIDARG;
        *ppvObj = nullptr;
        if (IsEqualIID(riid, IID_IUnknown) ||
            IsEqualIID(riid, IID_ITfLangBarItem) ||
            IsEqualIID(riid, JOVQO_IID_ITfLangBarItemButton)) {
            *ppvObj = static_cast<IJovqoTfLangBarItemButton *>(this);
            AddRef();
            return S_OK;
        }
        if (IsEqualIID(riid, IID_ITfSource)) {
            *ppvObj = static_cast<ITfSource *>(this);
            AddRef();
            return S_OK;
        }
        return E_NOINTERFACE;
    }
    STDMETHODIMP_(ULONG) AddRef() override { return InterlockedIncrement(&ref_); }
    STDMETHODIMP_(ULONG) Release() override {
        LONG r = InterlockedDecrement(&ref_);
        if (r == 0) delete this;
        return r;
    }

    STDMETHODIMP GetInfo(TF_LANGBARITEMINFO *pInfo) override {
        if (!pInfo) return E_INVALIDARG;
        *pInfo = info_;
        return S_OK;
    }
    STDMETHODIMP GetStatus(DWORD *pdwStatus) override {
        if (!pdwStatus) return E_INVALIDARG;
        *pdwStatus = 0;
        return S_OK;
    }
    STDMETHODIMP Show(BOOL) override { return E_NOTIMPL; }
    STDMETHODIMP GetTooltipString(BSTR *pbstrToolTip) override {
        if (!pbstrToolTip) return E_INVALIDARG;
        const WCHAR *tip = svc_->IsChineseMode()
            ? L"JOVQO 中文输入法（中文模式 · 点击切换中/英 · 右键打开控制台）"
            : L"JOVQO 中文输入法（英文模式 · 点击切换中/英 · 右键打开控制台）";
        *pbstrToolTip = SysAllocString(tip);
        return *pbstrToolTip ? S_OK : E_OUTOFMEMORY;
    }

    STDMETHODIMP OnClick(JOVQO_TfLBIClick click, POINT, const RECT *) override {
        if (click == JOVQO_TF_LBI_CLK_LEFT) {
            svc_->ToggleChineseMode();
        } else {
            svc_->OpenStudioPanel("sandbox");
        }
        return S_OK;
    }
    STDMETHODIMP InitMenu(IJovqoTfMenu *) override { return S_OK; }
    STDMETHODIMP OnMenuSelect(UINT) override { return S_OK; }
    STDMETHODIMP GetIcon(HICON *phIcon) override {
        if (!phIcon) return E_INVALIDARG;
        *phIcon = CreateModeIcon(svc_->IsChineseMode());
        return (*phIcon != nullptr) ? S_OK : E_FAIL;
    }
    STDMETHODIMP GetText(BSTR *pbstrText) override {
        if (!pbstrText) return E_INVALIDARG;
        *pbstrText = SysAllocString(svc_->IsChineseMode() ? L"中" : L"英");
        return *pbstrText ? S_OK : E_OUTOFMEMORY;
    }

    STDMETHODIMP AdviseSink(REFIID riid, IUnknown *punk, DWORD *pdwCookie) override {
        if (!IsEqualIID(riid, IID_ITfLangBarItemSink)) return CONNECT_E_CANNOTCONNECT;
        if (sink_) return CONNECT_E_ADVISELIMIT;
        if (FAILED(punk->QueryInterface(IID_ITfLangBarItemSink, reinterpret_cast<void **>(&sink_)))) {
            return E_INVALIDARG;
        }
        *pdwCookie = 1;
        return S_OK;
    }
    STDMETHODIMP UnadviseSink(DWORD dwCookie) override {
        if (dwCookie != 1 || !sink_) return CONNECT_E_NOCONNECTION;
        sink_->Release();
        sink_ = nullptr;
        return S_OK;
    }

    void NotifyUpdate() {
        if (sink_) {
            sink_->OnUpdate(TF_LBI_ICON | TF_LBI_TEXT | TF_LBI_TOOLTIP | TF_LBI_STATUS);
        }
    }

private:
    LONG ref_;
    CJovqoTextService *svc_;
    ITfLangBarItemSink *sink_;
    TF_LANGBARITEMINFO info_;
};

// ============================================================================
// CJovqoTextService Implementation
// ============================================================================
CJovqoTextService::CJovqoTextService() {
    DllAddRef();
}

CJovqoTextService::~CJovqoTextService() {
    SetComposition(nullptr);
    if (activeContext_) {
        activeContext_->Release();
        activeContext_ = nullptr;
    }
    DllRelease();
}

STDMETHODIMP CJovqoTextService::QueryInterface(REFIID riid, void **ppvObj) {
    if (!ppvObj) return E_INVALIDARG;
    *ppvObj = nullptr;
    if (IsEqualIID(riid, IID_IUnknown) ||
        IsEqualIID(riid, IID_ITfTextInputProcessor) ||
        IsEqualIID(riid, JOVQO_IID_ITfTextInputProcessorEx)) {
        *ppvObj = static_cast<IJovqoTfTextInputProcessorEx *>(this);
    } else if (IsEqualIID(riid, IID_ITfThreadMgrEventSink)) {
        *ppvObj = static_cast<ITfThreadMgrEventSink *>(this);
    } else if (IsEqualIID(riid, IID_ITfKeyEventSink)) {
        *ppvObj = static_cast<ITfKeyEventSink *>(this);
    } else if (IsEqualIID(riid, IID_ITfCompositionSink)) {
        *ppvObj = static_cast<ITfCompositionSink *>(this);
    } else if (IsEqualIID(riid, JOVQO_IID_ITfDisplayAttributeProvider)) {
        *ppvObj = static_cast<IJovqoTfDisplayAttributeProvider *>(this);
    } else {
        return E_NOINTERFACE;
    }
    AddRef();
    return S_OK;
}

STDMETHODIMP_(ULONG) CJovqoTextService::AddRef() {
    return InterlockedIncrement(&refCount_);
}

STDMETHODIMP_(ULONG) CJovqoTextService::Release() {
    LONG r = InterlockedDecrement(&refCount_);
    if (r == 0) delete this;
    return r;
}

STDMETHODIMP CJovqoTextService::Activate(ITfThreadMgr *ptim, TfClientId tid) {
    return ActivateEx(ptim, tid, 0);
}

STDMETHODIMP CJovqoTextService::ActivateEx(ITfThreadMgr *ptim, TfClientId tid, DWORD) {
    threadMgr_ = ptim;
    if (threadMgr_) threadMgr_->AddRef();
    clientId_ = tid;

    if (!InitThreadMgrEventSink() || !InitKeyEventSink()) {
        Deactivate();
        return E_FAIL;
    }

    InitPreservedKeys();
    InitDisplayAttributeAtom();
    InitLangBar();
    InitTimerWindow();

    // Sync initial mode from JOVQO daemon (launches daemon cleanly if not running)
    auto st = ipc_.GetStatus();
    if (st.ok) {
        chineseMode_ = st.chineseMode;
        fullWidthPunc_ = st.fullWidthPunc;
        shuangpinSemicolon_ = st.shuangpinSemicolon;
    }
    if (langBarBtn_) langBarBtn_->NotifyUpdate();

    return S_OK;
}

STDMETHODIMP CJovqoTextService::Deactivate() {
    UninitTimerWindow();
    candWin_.Destroy();
    SetComposition(nullptr);
    if (activeContext_) {
        activeContext_->Release();
        activeContext_ = nullptr;
    }
    rawBuf_.clear();

    UninitLangBar();
    UninitPreservedKeys();
    UninitKeyEventSink();
    UninitThreadMgrEventSink();

    if (threadMgr_) {
        threadMgr_->Release();
        threadMgr_ = nullptr;
    }
    clientId_ = TF_CLIENTID_NULL;
    return S_OK;
}

bool CJovqoTextService::InitThreadMgrEventSink() {
    ITfSource *src = nullptr;
    if (FAILED(threadMgr_->QueryInterface(IID_ITfSource, reinterpret_cast<void **>(&src)))) return false;
    HRESULT hr = src->AdviseSink(IID_ITfThreadMgrEventSink, static_cast<ITfThreadMgrEventSink *>(this), &threadMgrEventCookie_);
    src->Release();
    return SUCCEEDED(hr);
}

void CJovqoTextService::UninitThreadMgrEventSink() {
    if (!threadMgr_ || threadMgrEventCookie_ == TF_INVALID_COOKIE) return;
    ITfSource *src = nullptr;
    if (SUCCEEDED(threadMgr_->QueryInterface(IID_ITfSource, reinterpret_cast<void **>(&src)))) {
        src->UnadviseSink(threadMgrEventCookie_);
        src->Release();
    }
    threadMgrEventCookie_ = TF_INVALID_COOKIE;
}

bool CJovqoTextService::InitKeyEventSink() {
    ITfKeystrokeMgr *km = nullptr;
    if (FAILED(threadMgr_->QueryInterface(IID_ITfKeystrokeMgr, reinterpret_cast<void **>(&km)))) return false;
    HRESULT hr = km->AdviseKeyEventSink(clientId_, static_cast<ITfKeyEventSink *>(this), TRUE);
    km->Release();
    return SUCCEEDED(hr);
}

void CJovqoTextService::UninitKeyEventSink() {
    if (!threadMgr_) return;
    ITfKeystrokeMgr *km = nullptr;
    if (SUCCEEDED(threadMgr_->QueryInterface(IID_ITfKeystrokeMgr, reinterpret_cast<void **>(&km)))) {
        km->UnadviseKeyEventSink(clientId_);
        km->Release();
    }
}

void CJovqoTextService::InitPreservedKeys() {
    ITfKeystrokeMgr *km = nullptr;
    if (FAILED(threadMgr_->QueryInterface(IID_ITfKeystrokeMgr, reinterpret_cast<void **>(&km)))) return;
    const struct { REFGUID guid; UINT vk; const WCHAR *desc; } keys[] = {
        {GUID_JovqoKeyPrivacy,     'P', L"JOVQO Privacy Mode"},
        {GUID_JovqoKeyHandwriting, 'H', L"JOVQO Handwriting"},
        {GUID_JovqoKeyVoice,       'M', L"JOVQO Voice Input"},
        {GUID_JovqoKeyEmoji,       'E', L"JOVQO Emoji Panel"},
        {GUID_JovqoKeyClipboard,   'V', L"JOVQO Clipboard"},
    };
    for (const auto &k : keys) {
        TF_PRESERVEDKEY pk = {k.vk, TF_MOD_CONTROL | TF_MOD_SHIFT};
        km->PreserveKey(clientId_, k.guid, &pk, k.desc, static_cast<ULONG>(wcslen(k.desc)));
    }
    km->Release();
}

void CJovqoTextService::UninitPreservedKeys() {
    if (!threadMgr_) return;
    ITfKeystrokeMgr *km = nullptr;
    if (FAILED(threadMgr_->QueryInterface(IID_ITfKeystrokeMgr, reinterpret_cast<void **>(&km)))) return;
    const struct { REFGUID guid; UINT vk; } keys[] = {
        {GUID_JovqoKeyPrivacy, 'P'}, {GUID_JovqoKeyHandwriting, 'H'},
        {GUID_JovqoKeyVoice, 'M'},   {GUID_JovqoKeyEmoji, 'E'},
        {GUID_JovqoKeyClipboard, 'V'},
    };
    for (const auto &k : keys) {
        TF_PRESERVEDKEY pk = {k.vk, TF_MOD_CONTROL | TF_MOD_SHIFT};
        km->UnpreserveKey(k.guid, &pk);
    }
    km->Release();
}

void CJovqoTextService::InitDisplayAttributeAtom() {
    ITfCategoryMgr *catMgr = nullptr;
    if (SUCCEEDED(CoCreateInstance(CLSID_TF_CategoryMgr, nullptr, CLSCTX_INPROC_SERVER,
                                   IID_ITfCategoryMgr, reinterpret_cast<void **>(&catMgr)))) {
        catMgr->RegisterGUID(GUID_JovqoDisplayAttrInput, &displayAttrAtom_);
        catMgr->Release();
    }
}

void CJovqoTextService::InitLangBar() {
    ITfLangBarItemMgr *mgr = nullptr;
    if (FAILED(threadMgr_->QueryInterface(IID_ITfLangBarItemMgr, reinterpret_cast<void **>(&mgr)))) return;
    langBarBtn_ = new CJovqoLangBarButton(this);
    if (FAILED(mgr->AddItem(static_cast<ITfLangBarItem *>(langBarBtn_)))) {
        langBarBtn_->Release();
        langBarBtn_ = nullptr;
    }
    mgr->Release();
}

void CJovqoTextService::UninitLangBar() {
    if (!langBarBtn_ || !threadMgr_) return;
    ITfLangBarItemMgr *mgr = nullptr;
    if (SUCCEEDED(threadMgr_->QueryInterface(IID_ITfLangBarItemMgr, reinterpret_cast<void **>(&mgr)))) {
        mgr->RemoveItem(static_cast<ITfLangBarItem *>(langBarBtn_));
        mgr->Release();
    }
    langBarBtn_->Release();
    langBarBtn_ = nullptr;
}

void CJovqoTextService::InitTimerWindow() {
    WNDCLASSEXW wc = {};
    wc.cbSize = sizeof(wc);
    wc.lpfnWndProc = TimerWndProc;
    wc.hInstance = g_hInst;
    wc.lpszClassName = kTimerWndClass;
    RegisterClassExW(&wc);

    timerHwnd_ = CreateWindowExW(0, kTimerWndClass, L"", 0, 0, 0, 0, 0, HWND_MESSAGE, nullptr, g_hInst, this);
    if (timerHwnd_) {
        SetTimer(timerHwnd_, kPollTimerId, 200, nullptr);
    }
}

void CJovqoTextService::UninitTimerWindow() {
    if (timerHwnd_) {
        KillTimer(timerHwnd_, kPollTimerId);
        DestroyWindow(timerHwnd_);
        timerHwnd_ = nullptr;
    }
}

LRESULT CALLBACK CJovqoTextService::TimerWndProc(HWND hwnd, UINT msg, WPARAM wp, LPARAM lp) {
    if (msg == WM_NCCREATE) {
        auto *cs = reinterpret_cast<CREATESTRUCTW *>(lp);
        SetWindowLongPtrW(hwnd, GWLP_USERDATA, reinterpret_cast<LONG_PTR>(cs->lpCreateParams));
        return TRUE;
    }
    auto *self = reinterpret_cast<CJovqoTextService *>(GetWindowLongPtrW(hwnd, GWLP_USERDATA));
    if (msg == WM_TIMER && wp == kPollTimerId && self) {
        self->PollExternalCommits();
        return 0;
    }
    return DefWindowProcW(hwnd, msg, wp, lp);
}

void CJovqoTextService::PollExternalCommits() {
    // Only pull Handwriting / Voice / Emoji / Clipboard queued commits when this thread has an active TSF focus context
    if (!activeContext_ || !rawBuf_.empty()) return;
    HWND fg = GetForegroundWindow();
    if (!fg) return;
    DWORD fgPid = 0;
    GetWindowThreadProcessId(fg, &fgPid);
    if (fgPid != GetCurrentProcessId()) return;

    std::wstring pending = ipc_.PollPendingCommit();
    if (!pending.empty()) {
        InsertDirectText(activeContext_, pending);
    }
}

// ============================================================================
// ITfThreadMgrEventSink
// ============================================================================
STDMETHODIMP CJovqoTextService::OnInitDocumentMgr(ITfDocumentMgr *) { return S_OK; }
STDMETHODIMP CJovqoTextService::OnUninitDocumentMgr(ITfDocumentMgr *) { return S_OK; }
STDMETHODIMP CJovqoTextService::OnPushContext(ITfContext *) { return S_OK; }
STDMETHODIMP CJovqoTextService::OnPopContext(ITfContext *) { return S_OK; }

STDMETHODIMP CJovqoTextService::OnSetFocus(ITfDocumentMgr *pdimFocus, ITfDocumentMgr *) {
    if (activeContext_) {
        activeContext_->Release();
        activeContext_ = nullptr;
    }
    if (pdimFocus) {
        pdimFocus->GetTop(&activeContext_);
    } else {
        rawBuf_.clear();
        candWin_.Hide();
    }
    return S_OK;
}

// ============================================================================
// ITfKeyEventSink
// ============================================================================
STDMETHODIMP CJovqoTextService::OnSetFocus(BOOL fForeground) {
    if (!fForeground) {
        candWin_.Hide();
    }
    return S_OK;
}

bool CJovqoTextService::WillEatKeyDown(WPARAM vk, bool shift, bool ctrl, bool alt) const {
    if (ctrl || alt) return false;
    if ((GetKeyState(VK_CAPITAL) & 0x0001) != 0) return false;
    if (!chineseMode_) return false;

    bool composing = !rawBuf_.empty();
    if (vk >= 'A' && vk <= 'Z') return true;
    if (composing) {
        if (vk == VK_OEM_7 && !shift) return true;
        if (vk == VK_OEM_1 && !shift && shuangpinSemicolon_) return true;
        if (vk == VK_BACK || vk == VK_ESCAPE || vk == VK_RETURN || vk == VK_SPACE ||
            vk == VK_LEFT || vk == VK_RIGHT || vk == VK_UP || vk == VK_DOWN ||
            vk == VK_PRIOR || vk == VK_NEXT) {
            return true;
        }
        if (!shift && (vk == VK_OEM_MINUS || vk == VK_OEM_PLUS || vk == VK_OEM_COMMA || vk == VK_OEM_PERIOD)) {
            return true;
        }
        if (!shift && vk >= '1' && vk <= '9') {
            int idx = static_cast<int>(vk - '1');
            if (idx < std::max(5, lastQuery_.candidateCount)) return true;
        }
        return false;
    }

    // Smart Chinese punctuation when not composing
    if (fullWidthPunc_) {
        char ch = 0;
        if (VkToPuncAscii(vk, shift, ch)) return true;
    }
    return false;
}

STDMETHODIMP CJovqoTextService::OnTestKeyDown(ITfContext *, WPARAM wParam, LPARAM, BOOL *pfEaten) {
    if (!pfEaten) return E_INVALIDARG;
    bool shift = (GetKeyState(VK_SHIFT) & 0x8000) != 0;
    bool ctrl = (GetKeyState(VK_CONTROL) & 0x8000) != 0;
    bool alt = (GetKeyState(VK_MENU) & 0x8000) != 0;

    if (wParam == VK_SHIFT || wParam == VK_LSHIFT || wParam == VK_RSHIFT) {
        *pfEaten = FALSE;
        return S_OK;
    }
    *pfEaten = WillEatKeyDown(wParam, shift, ctrl, alt) ? TRUE : FALSE;
    return S_OK;
}

STDMETHODIMP CJovqoTextService::OnKeyDown(ITfContext *pic, WPARAM wParam, LPARAM, BOOL *pfEaten) {
    if (!pfEaten) return E_INVALIDARG;
    bool shift = (GetKeyState(VK_SHIFT) & 0x8000) != 0;
    bool ctrl = (GetKeyState(VK_CONTROL) & 0x8000) != 0;
    bool alt = (GetKeyState(VK_MENU) & 0x8000) != 0;

    if (wParam == VK_SHIFT || wParam == VK_LSHIFT || wParam == VK_RSHIFT) {
        if (!ctrl && !alt) shiftOnlyDown_ = true;
        *pfEaten = FALSE;
        return S_OK;
    }
    shiftOnlyDown_ = false;

    if (!WillEatKeyDown(wParam, shift, ctrl, alt)) {
        if (rawBuf_.empty() && !shift && !ctrl && !alt && wParam >= '0' && wParam <= '9') {
            lastChar_ = std::wstring(1, static_cast<WCHAR>(wParam));
        }
        *pfEaten = FALSE;
        return S_OK;
    }

    *pfEaten = TRUE;
    bool composing = !rawBuf_.empty();

    // Letters A-Z
    if (wParam >= 'A' && wParam <= 'Z') {
        char ch = static_cast<char>(shift ? wParam : (wParam - 'A' + 'a'));
        if (rawBuf_.size() < 40) rawBuf_.push_back(ch);
        RefreshQueryAndUI(pic);
        return S_OK;
    }

    // Apostrophe or Shuangpin semicolon
    if (composing && wParam == VK_OEM_7 && !shift) {
        rawBuf_.push_back('\'');
        RefreshQueryAndUI(pic);
        return S_OK;
    }
    if (composing && wParam == VK_OEM_1 && !shift && shuangpinSemicolon_) {
        rawBuf_.push_back(';');
        RefreshQueryAndUI(pic);
        return S_OK;
    }

    if (composing) {
        switch (wParam) {
            case VK_BACK:
                rawBuf_.pop_back();
                if (rawBuf_.empty()) CancelComposition(pic);
                else RefreshQueryAndUI(pic);
                return S_OK;
            case VK_ESCAPE:
                CancelComposition(pic);
                return S_OK;
            case VK_RETURN:
                CommitRawAndClear(pic);
                return S_OK;
            case VK_SPACE:
                CommitCandidateLocal(pic, selected_);
                return S_OK;
            case VK_OEM_MINUS:
            case VK_OEM_COMMA:
            case VK_PRIOR: {
                page_ = std::max(0, page_ - 1);
                selected_ = 0;
                candWin_.ShowAndRender(lastQuery_, page_, selected_, caretRect_,
                    [this, pic](int idx) { CommitCandidateLocal(pic, idx); });
                return S_OK;
            }
            case VK_OEM_PLUS:
            case VK_OEM_PERIOD:
            case VK_NEXT: {
                int ps = std::max(5, std::min(9, lastQuery_.candidateCount));
                int maxPg = std::max(0, (static_cast<int>(lastQuery_.candidates.size()) + ps - 1) / ps - 1);
                page_ = std::min(maxPg, page_ + 1);
                selected_ = 0;
                candWin_.ShowAndRender(lastQuery_, page_, selected_, caretRect_,
                    [this, pic](int idx) { CommitCandidateLocal(pic, idx); });
                return S_OK;
            }
            case VK_LEFT:
            case VK_UP: {
                int ps = std::max(5, std::min(9, lastQuery_.candidateCount));
                int rem = std::min(ps, static_cast<int>(lastQuery_.candidates.size()) - page_ * ps);
                if (rem > 0) selected_ = (selected_ - 1 + rem) % rem;
                candWin_.ShowAndRender(lastQuery_, page_, selected_, caretRect_,
                    [this, pic](int idx) { CommitCandidateLocal(pic, idx); });
                return S_OK;
            }
            case VK_RIGHT:
            case VK_DOWN: {
                int ps = std::max(5, std::min(9, lastQuery_.candidateCount));
                int rem = std::min(ps, static_cast<int>(lastQuery_.candidates.size()) - page_ * ps);
                if (rem > 0) selected_ = (selected_ + 1) % rem;
                candWin_.ShowAndRender(lastQuery_, page_, selected_, caretRect_,
                    [this, pic](int idx) { CommitCandidateLocal(pic, idx); });
                return S_OK;
            }
        }
        if (!shift && wParam >= '1' && wParam <= '9') {
            CommitCandidateLocal(pic, static_cast<int>(wParam - '1'));
            return S_OK;
        }
    }

    // Smart Chinese punctuation when not composing
    char puncCh = 0;
    if (!composing && fullWidthPunc_ && VkToPuncAscii(wParam, shift, puncCh)) {
        std::wstring mapped = ipc_.Punctuation(puncCh, lastChar_);
        InsertDirectText(pic, mapped);
        if (!mapped.empty()) lastChar_ = mapped.substr(mapped.size() - 1);
        return S_OK;
    }

    return S_OK;
}

STDMETHODIMP CJovqoTextService::OnTestKeyUp(ITfContext *, WPARAM, LPARAM, BOOL *pfEaten) {
    if (!pfEaten) return E_INVALIDARG;
    *pfEaten = FALSE;
    return S_OK;
}

STDMETHODIMP CJovqoTextService::OnKeyUp(ITfContext *pic, WPARAM wParam, LPARAM, BOOL *pfEaten) {
    if (!pfEaten) return E_INVALIDARG;
    *pfEaten = FALSE;
    if ((wParam == VK_SHIFT || wParam == VK_LSHIFT || wParam == VK_RSHIFT) && shiftOnlyDown_) {
        shiftOnlyDown_ = false;
        if (!rawBuf_.empty()) {
            CommitRawAndClear(pic);
        }
        ToggleChineseMode();
    }
    return S_OK;
}

STDMETHODIMP CJovqoTextService::OnPreservedKey(ITfContext *, REFGUID rguid, BOOL *pfEaten) {
    if (!pfEaten) return E_INVALIDARG;
    *pfEaten = TRUE;
    if (IsEqualGUID(rguid, GUID_JovqoKeyPrivacy)) {
        ipc_.TogglePrivacy();
    } else if (IsEqualGUID(rguid, GUID_JovqoKeyHandwriting)) {
        ipc_.OpenPanel("handwriting");
    } else if (IsEqualGUID(rguid, GUID_JovqoKeyVoice)) {
        ipc_.OpenPanel("voice");
    } else if (IsEqualGUID(rguid, GUID_JovqoKeyEmoji)) {
        ipc_.OpenPanel("emoji");
    } else if (IsEqualGUID(rguid, GUID_JovqoKeyClipboard)) {
        ipc_.OpenPanel("clipboard");
    } else {
        *pfEaten = FALSE;
    }
    return S_OK;
}

// ============================================================================
// ITfCompositionSink & ITfDisplayAttributeProvider
// ============================================================================
STDMETHODIMP CJovqoTextService::OnCompositionTerminated(TfEditCookie, ITfComposition *) {
    SetComposition(nullptr);
    rawBuf_.clear();
    candWin_.Hide();
    return S_OK;
}

STDMETHODIMP CJovqoTextService::EnumDisplayAttributeInfo(IEnumTfDisplayAttributeInfo **ppEnum) {
    if (!ppEnum) return E_INVALIDARG;
    *ppEnum = new CJovqoEnumDisplayAttr();
    return S_OK;
}

STDMETHODIMP CJovqoTextService::GetDisplayAttributeInfo(REFGUID guid, ITfDisplayAttributeInfo **ppInfo) {
    if (!ppInfo) return E_INVALIDARG;
    *ppInfo = nullptr;
    if (IsEqualGUID(guid, GUID_JovqoDisplayAttrInput)) {
        *ppInfo = new CJovqoDisplayAttributeInfo();
        return S_OK;
    }
    return E_INVALIDARG;
}

void CJovqoTextService::SetComposition(ITfComposition *comp) {
    if (composition_) composition_->Release();
    composition_ = comp;
    if (composition_) composition_->AddRef();
}

void CJovqoTextService::ToggleChineseMode() {
    auto st = ipc_.ToggleLang();
    if (st.ok) {
        chineseMode_ = st.chineseMode;
    } else {
        chineseMode_ = !chineseMode_;
    }
    if (langBarBtn_) langBarBtn_->NotifyUpdate();
}

void CJovqoTextService::OpenStudioPanel(const std::string &tab) {
    ipc_.OpenPanel(tab);
}

// ============================================================================
// Composition & EditSession Execution
// ============================================================================
void CJovqoTextService::RefreshQueryAndUI(ITfContext *pic) {
    lastQuery_ = ipc_.Query(rawBuf_);
    if (!lastQuery_.ok) {
        // Fallback: if daemon is still starting up, show raw text gracefully
        lastQuery_.displayCode = JovqoIpcClient::Utf8ToWide(rawBuf_);
        lastQuery_.candidates.clear();
        lastQuery_.candidates.push_back({lastQuery_.displayCode, L"", L"", L"", 0});
    } else {
        chineseMode_ = lastQuery_.chineseMode;
        fullWidthPunc_ = lastQuery_.fullWidthPunc;
    }
    page_ = 0;
    selected_ = 0;

    auto *sess = new CJovqoEditSession(this, pic, EditAction::UpdateComp, lastQuery_.displayCode);
    HRESULT hrSess = S_OK;
    pic->RequestEditSession(clientId_, sess, TF_ES_SYNC | TF_ES_READWRITE, &hrSess);
    sess->Release();

    candWin_.ShowAndRender(lastQuery_, page_, selected_, caretRect_,
        [this, pic](int idx) { CommitCandidateLocal(pic, idx); });
}

void CJovqoTextService::CommitCandidateLocal(ITfContext *pic, int localIdx) {
    int ps = std::max(5, std::min(9, lastQuery_.candidateCount));
    int globalIdx = page_ * ps + localIdx;
    if (globalIdx < 0 || globalIdx >= static_cast<int>(lastQuery_.candidates.size())) {
        CommitRawAndClear(pic);
        return;
    }

    const JovqoCandidate chosen = lastQuery_.candidates[globalIdx];
    std::wstring prev = lastCommitted_;
    lastCommitted_ = chosen.text;
    if (!chosen.text.empty()) lastChar_ = chosen.text.substr(chosen.text.size() - 1);

    auto *sess = new CJovqoEditSession(this, pic, EditAction::CommitComp, chosen.text);
    HRESULT hrSess = S_OK;
    pic->RequestEditSession(clientId_, sess, TF_ES_SYNC | TF_ES_READWRITE, &hrSess);
    sess->Release();

    ipc_.Commit(prev, chosen.text, chosen.code);

    if (chosen.consumeLen > 0 && chosen.consumeLen < static_cast<int>(rawBuf_.size())) {
        rawBuf_ = rawBuf_.substr(static_cast<size_t>(chosen.consumeLen));
        RefreshQueryAndUI(pic);
    } else {
        rawBuf_.clear();
        candWin_.Hide();
    }
}

void CJovqoTextService::CommitRawAndClear(ITfContext *pic) {
    std::wstring rawW = JovqoIpcClient::Utf8ToWide(rawBuf_);
    rawBuf_.clear();
    candWin_.Hide();
    if (!rawW.empty()) {
        lastChar_ = rawW.substr(rawW.size() - 1);
        auto *sess = new CJovqoEditSession(this, pic, EditAction::CommitComp, rawW);
        HRESULT hrSess = S_OK;
        pic->RequestEditSession(clientId_, sess, TF_ES_SYNC | TF_ES_READWRITE, &hrSess);
        sess->Release();
    }
}

void CJovqoTextService::CancelComposition(ITfContext *pic) {
    rawBuf_.clear();
    candWin_.Hide();
    auto *sess = new CJovqoEditSession(this, pic, EditAction::CancelComp, L"");
    HRESULT hrSess = S_OK;
    pic->RequestEditSession(clientId_, sess, TF_ES_SYNC | TF_ES_READWRITE, &hrSess);
    sess->Release();
}

void CJovqoTextService::InsertDirectText(ITfContext *pic, const std::wstring &text) {
    if (!pic || text.empty()) return;
    auto *sess = new CJovqoEditSession(this, pic, EditAction::DirectInsert, text);
    HRESULT hrSess = S_OK;
    pic->RequestEditSession(clientId_, sess, TF_ES_SYNC | TF_ES_READWRITE, &hrSess);
    sess->Release();
}

HRESULT CJovqoTextService::ExecuteUpdateComposition(TfEditCookie ec, ITfContext *pic, const std::wstring &preedit) {
    if (!composition_) {
        ITfInsertAtSelection *ins = nullptr;
        ITfContextComposition *ctxComp = nullptr;
        if (SUCCEEDED(pic->QueryInterface(IID_ITfInsertAtSelection, reinterpret_cast<void **>(&ins))) &&
            SUCCEEDED(pic->QueryInterface(IID_ITfContextComposition, reinterpret_cast<void **>(&ctxComp)))) {
            ITfRange *range = nullptr;
            if (SUCCEEDED(ins->InsertTextAtSelection(ec, TF_IAS_QUERYONLY, nullptr, 0, &range)) && range) {
                ITfComposition *newComp = nullptr;
                if (SUCCEEDED(ctxComp->StartComposition(ec, range, static_cast<ITfCompositionSink *>(this), &newComp)) && newComp) {
                    SetComposition(newComp);
                    newComp->Release();
                }
                range->Release();
            }
        }
        if (ins) ins->Release();
        if (ctxComp) ctxComp->Release();
    }

    if (!composition_) return S_OK;

    ITfRange *range = nullptr;
    if (SUCCEEDED(composition_->GetRange(&range)) && range) {
        range->SetText(ec, 0, preedit.c_str(), static_cast<LONG>(preedit.size()));

        // Apply Champagne Gold dotted display attribute on active preedit range
        if (displayAttrAtom_ != TF_INVALID_GUIDATOM) {
            ITfProperty *prop = nullptr;
            if (SUCCEEDED(pic->GetProperty(GUID_PROP_ATTRIBUTE, &prop)) && prop) {
                VARIANT var;
                VariantInit(&var);
                var.vt = VT_I4;
                var.lVal = static_cast<LONG>(displayAttrAtom_);
                prop->SetValue(ec, range, &var);
                prop->Release();
            }
        }

        // Query exact on-screen caret rectangle from the host TSF application!
        ITfContextView *view = nullptr;
        if (SUCCEEDED(pic->GetActiveView(&view)) && view) {
            RECT rc = {};
            BOOL clipped = FALSE;
            if (SUCCEEDED(view->GetTextExt(ec, range, &rc, &clipped))) {
                caretRect_ = rc;
            }
            view->Release();
        }

        // Collapse caret to end of preedit range
        ITfRange *caretEnd = nullptr;
        if (SUCCEEDED(range->Clone(&caretEnd)) && caretEnd) {
            caretEnd->Collapse(ec, TF_ANCHOR_END);
            TF_SELECTION sel = {};
            sel.range = caretEnd;
            sel.style.ase = TF_AE_NONE;
            sel.style.fInterimChar = FALSE;
            pic->SetSelection(ec, 1, &sel);
            caretEnd->Release();
        }
        range->Release();
    }
    return S_OK;
}

HRESULT CJovqoTextService::ExecuteCommitComposition(TfEditCookie ec, ITfContext *pic, const std::wstring &commitText) {
    if (!composition_) {
        return ExecuteInsertDirect(ec, pic, commitText);
    }

    ITfRange *range = nullptr;
    if (SUCCEEDED(composition_->GetRange(&range)) && range) {
        // Clear preedit display attribute before committing final text
        ITfProperty *prop = nullptr;
        if (SUCCEEDED(pic->GetProperty(GUID_PROP_ATTRIBUTE, &prop)) && prop) {
            prop->Clear(ec, range);
            prop->Release();
        }

        range->SetText(ec, 0, commitText.c_str(), static_cast<LONG>(commitText.size()));
        range->Collapse(ec, TF_ANCHOR_END);
        TF_SELECTION sel = {};
        sel.range = range;
        sel.style.ase = TF_AE_NONE;
        sel.style.fInterimChar = FALSE;
        pic->SetSelection(ec, 1, &sel);
        range->Release();
    }
    composition_->EndComposition(ec);
    SetComposition(nullptr);
    return S_OK;
}

HRESULT CJovqoTextService::ExecuteCancelComposition(TfEditCookie ec, ITfContext *pic) {
    if (!composition_) return S_OK;
    ITfRange *range = nullptr;
    if (SUCCEEDED(composition_->GetRange(&range)) && range) {
        ITfProperty *prop = nullptr;
        if (SUCCEEDED(pic->GetProperty(GUID_PROP_ATTRIBUTE, &prop)) && prop) {
            prop->Clear(ec, range);
            prop->Release();
        }
        range->SetText(ec, 0, L"", 0);
        range->Collapse(ec, TF_ANCHOR_START);
        TF_SELECTION sel = {};
        sel.range = range;
        sel.style.ase = TF_AE_NONE;
        sel.style.fInterimChar = FALSE;
        pic->SetSelection(ec, 1, &sel);
        range->Release();
    }
    composition_->EndComposition(ec);
    SetComposition(nullptr);
    return S_OK;
}

HRESULT CJovqoTextService::ExecuteInsertDirect(TfEditCookie ec, ITfContext *pic, const std::wstring &text) {
    ITfInsertAtSelection *ins = nullptr;
    if (SUCCEEDED(pic->QueryInterface(IID_ITfInsertAtSelection, reinterpret_cast<void **>(&ins))) && ins) {
        ITfRange *range = nullptr;
        if (SUCCEEDED(ins->InsertTextAtSelection(ec, 0, text.c_str(), static_cast<LONG>(text.size()), &range)) && range) {
            range->Collapse(ec, TF_ANCHOR_END);
            TF_SELECTION sel = {};
            sel.range = range;
            sel.style.ase = TF_AE_NONE;
            sel.style.fInterimChar = FALSE;
            pic->SetSelection(ec, 1, &sel);
            range->Release();
        }
        ins->Release();
    }
    return S_OK;
}
