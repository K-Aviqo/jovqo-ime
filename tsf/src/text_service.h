#pragma once

#include "tsf_defs.h"
#include "ipc_client.h"
#include "candidate_window.h"

#include <string>

class CJovqoLangBarButton;

class CJovqoTextService final
    : public IJovqoTfTextInputProcessorEx
    , public ITfThreadMgrEventSink
    , public ITfKeyEventSink
    , public ITfCompositionSink
    , public IJovqoTfDisplayAttributeProvider {
public:
    CJovqoTextService();
    ~CJovqoTextService();

    // IUnknown
    STDMETHODIMP QueryInterface(REFIID riid, void **ppvObj) override;
    STDMETHODIMP_(ULONG) AddRef() override;
    STDMETHODIMP_(ULONG) Release() override;

    // ITfTextInputProcessor / ITfTextInputProcessorEx
    STDMETHODIMP Activate(ITfThreadMgr *ptim, TfClientId tid) override;
    STDMETHODIMP Deactivate() override;
    STDMETHODIMP ActivateEx(ITfThreadMgr *ptim, TfClientId tid, DWORD dwFlags) override;

    // ITfThreadMgrEventSink
    STDMETHODIMP OnInitDocumentMgr(ITfDocumentMgr *pdim) override;
    STDMETHODIMP OnUninitDocumentMgr(ITfDocumentMgr *pdim) override;
    STDMETHODIMP OnSetFocus(ITfDocumentMgr *pdimFocus, ITfDocumentMgr *pdimPrevFocus) override;
    STDMETHODIMP OnPushContext(ITfContext *pic) override;
    STDMETHODIMP OnPopContext(ITfContext *pic) override;

    // ITfKeyEventSink
    STDMETHODIMP OnSetFocus(BOOL fForeground) override;
    STDMETHODIMP OnTestKeyDown(ITfContext *pic, WPARAM wParam, LPARAM lParam, BOOL *pfEaten) override;
    STDMETHODIMP OnKeyDown(ITfContext *pic, WPARAM wParam, LPARAM lParam, BOOL *pfEaten) override;
    STDMETHODIMP OnTestKeyUp(ITfContext *pic, WPARAM wParam, LPARAM lParam, BOOL *pfEaten) override;
    STDMETHODIMP OnKeyUp(ITfContext *pic, WPARAM wParam, LPARAM lParam, BOOL *pfEaten) override;
    STDMETHODIMP OnPreservedKey(ITfContext *pic, REFGUID rguid, BOOL *pfEaten) override;

    // ITfCompositionSink
    STDMETHODIMP OnCompositionTerminated(TfEditCookie ecWrite, ITfComposition *pComposition) override;

    // ITfDisplayAttributeProvider
    STDMETHODIMP EnumDisplayAttributeInfo(IEnumTfDisplayAttributeInfo **ppEnum) override;
    STDMETHODIMP GetDisplayAttributeInfo(REFGUID guid, ITfDisplayAttributeInfo **ppInfo) override;

    // Internal helpers invoked by EditSessions & LangBar
    void SetComposition(ITfComposition *comp);
    ITfComposition *GetComposition() const { return composition_; }
    TfGuidAtom DisplayAttrAtom() const { return displayAttrAtom_; }
    void UpdateCaretRect(const RECT &rc) { caretRect_ = rc; }

    bool IsChineseMode() const { return chineseMode_; }
    void ToggleChineseMode();
    void OpenStudioPanel(const std::string &tab);

    // Edit session callbacks
    HRESULT ExecuteUpdateComposition(TfEditCookie ec, ITfContext *pic, const std::wstring &preedit);
    HRESULT ExecuteCommitComposition(TfEditCookie ec, ITfContext *pic, const std::wstring &commitText);
    HRESULT ExecuteCancelComposition(TfEditCookie ec, ITfContext *pic);
    HRESULT ExecuteInsertDirect(TfEditCookie ec, ITfContext *pic, const std::wstring &text);

private:
    bool InitThreadMgrEventSink();
    void UninitThreadMgrEventSink();
    bool InitKeyEventSink();
    void UninitKeyEventSink();
    void InitPreservedKeys();
    void UninitPreservedKeys();
    void InitDisplayAttributeAtom();
    void InitLangBar();
    void UninitLangBar();
    void InitTimerWindow();
    void UninitTimerWindow();

    bool WillEatKeyDown(WPARAM vk, bool shift, bool ctrl, bool alt) const;
    void RefreshQueryAndUI(ITfContext *pic);
    void CommitCandidateLocal(ITfContext *pic, int localIdx);
    void CommitRawAndClear(ITfContext *pic);
    void CancelComposition(ITfContext *pic);
    void InsertDirectText(ITfContext *pic, const std::wstring &text);
    void PollExternalCommits();

    static LRESULT CALLBACK TimerWndProc(HWND hwnd, UINT msg, WPARAM wp, LPARAM lp);

    LONG refCount_ = 1;
    ITfThreadMgr *threadMgr_ = nullptr;
    TfClientId clientId_ = TF_CLIENTID_NULL;
    DWORD threadMgrEventCookie_ = TF_INVALID_COOKIE;
    TfGuidAtom displayAttrAtom_ = TF_INVALID_GUIDATOM;

    ITfComposition *composition_ = nullptr;
    ITfContext *activeContext_ = nullptr;
    CJovqoLangBarButton *langBarBtn_ = nullptr;

    JovqoIpcClient ipc_;
    CJovqoCandidateWindow candWin_;
    HWND timerHwnd_ = nullptr;

    // Live IME session state
    bool chineseMode_ = true;
    bool fullWidthPunc_ = true;
    bool shuangpinSemicolon_ = false;
    bool shiftOnlyDown_ = false;
    std::string rawBuf_;
    JovqoQueryResp lastQuery_;
    int page_ = 0;
    int selected_ = 0;
    std::wstring lastCommitted_;
    std::wstring lastChar_;
    RECT caretRect_ = {};
};
