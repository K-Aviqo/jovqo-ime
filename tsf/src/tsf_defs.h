#pragma once

#ifndef WIN32_LEAN_AND_MEAN
#define WIN32_LEAN_AND_MEAN
#endif

#include <windows.h>
#include <msctf.h>
#include <ctfutb.h>
#include <olectl.h>
#ifdef JOVQO_DEFINE_GUIDS
#include <initguid.h>
#endif

// ============================================================================
// JOVQO Chinese IME Permanent COM & TSF GUIDs
// Brand: JOVQO | Author: JOVQO
// ============================================================================

// {8B5E42C1-9F3A-4E7D-A218-6C9F1A04E7B2}
DEFINE_GUID(CLSID_JovqoTextService,
    0x8b5e42c1, 0x9f3a, 0x4e7d, 0xa2, 0x18, 0x6c, 0x9f, 0x1a, 0x04, 0xe7, 0xb2);

// {8B5E42C2-9F3A-4E7D-A218-6C9F1A04E7B2}
DEFINE_GUID(GUID_JovqoProfile,
    0x8b5e42c2, 0x9f3a, 0x4e7d, 0xa2, 0x18, 0x6c, 0x9f, 0x1a, 0x04, 0xe7, 0xb2);

// {8B5E42C3-9F3A-4E7D-A218-6C9F1A04E7B2}
DEFINE_GUID(GUID_JovqoDisplayAttrInput,
    0x8b5e42c3, 0x9f3a, 0x4e7d, 0xa2, 0x18, 0x6c, 0x9f, 0x1a, 0x04, 0xe7, 0xb2);

// Preserved Hotkey GUIDs
// {8B5E42C4-9F3A-4E7D-A218-6C9F1A04E7B2} Ctrl+Shift+P -> Privacy Mode
DEFINE_GUID(GUID_JovqoKeyPrivacy,
    0x8b5e42c4, 0x9f3a, 0x4e7d, 0xa2, 0x18, 0x6c, 0x9f, 0x1a, 0x04, 0xe7, 0xb2);

// {8B5E42C5-9F3A-4E7D-A218-6C9F1A04E7B2} Ctrl+Shift+H -> Handwriting Pad
DEFINE_GUID(GUID_JovqoKeyHandwriting,
    0x8b5e42c5, 0x9f3a, 0x4e7d, 0xa2, 0x18, 0x6c, 0x9f, 0x1a, 0x04, 0xe7, 0xb2);

// {8B5E42C6-9F3A-4E7D-A218-6C9F1A04E7B2} Ctrl+Shift+M -> Voice Input
DEFINE_GUID(GUID_JovqoKeyVoice,
    0x8b5e42c6, 0x9f3a, 0x4e7d, 0xa2, 0x18, 0x6c, 0x9f, 0x1a, 0x04, 0xe7, 0xb2);

// {8B5E42C7-9F3A-4E7D-A218-6C9F1A04E7B2} Ctrl+Shift+E -> Emoji Panel
DEFINE_GUID(GUID_JovqoKeyEmoji,
    0x8b5e42c7, 0x9f3a, 0x4e7d, 0xa2, 0x18, 0x6c, 0x9f, 0x1a, 0x04, 0xe7, 0xb2);

// {8B5E42C8-9F3A-4E7D-A218-6C9F1A04E7B2} Ctrl+Shift+V -> Clipboard History
DEFINE_GUID(GUID_JovqoKeyClipboard,
    0x8b5e42c8, 0x9f3a, 0x4e7d, 0xa2, 0x18, 0x6c, 0x9f, 0x1a, 0x04, 0xe7, 0xb2);

// ============================================================================
// Standard Microsoft Windows 8/10/11 TSF GUIDs & Interfaces (MinGW-w64 compat)
// ============================================================================

#ifndef TF_IPP_CAPS_DISABLEONTRANSITORY
#define TF_IPP_CAPS_DISABLEONTRANSITORY 0x00000001
#define TF_IPP_CAPS_SECUREMODESUPPORT   0x00000002
#define TF_IPP_CAPS_UIELEMENTENABLED    0x00000004
#define TF_IPP_CAPS_COMLESSSUPPORT      0x00000008
#define TF_IPP_CAPS_WOW16SUPPORT        0x00000010
#define TF_IPP_CAPS_IMMERSIVESUPPORT    0x00010000
#define TF_IPP_CAPS_SYSTRAYSUPPORT      0x00020000
#endif

#ifndef TF_LBI_STYLE_BTN_BUTTON
#define TF_LBI_STYLE_BTN_BUTTON 0x00010000
#define TF_LBI_STYLE_BTN_MENU   0x00020000
#define TF_LBI_STYLE_SHOWNINTRAY 0x00000002
#define TF_LBI_STYLE_SHOWNINTRAYONLY 0x00000008
#define TF_LBI_ICON 0x00000001
#define TF_LBI_TEXT 0x00000002
#define TF_LBI_TOOLTIP 0x00000004
#define TF_LBI_STATUS 0x00000010
#endif

// Standard TSF Category GUIDs required for Windows 10/11 Settings, Taskbar & UWP/Immersive apps
DEFINE_GUID(JOVQO_GUID_TFCAT_TIPCAP_SECUREMODE,
    0x49d2f9ce, 0x1f5e, 0x11d7, 0xa6, 0xd3, 0x00, 0x06, 0x5b, 0x84, 0x43, 0x5c);

DEFINE_GUID(JOVQO_GUID_TFCAT_TIPCAP_UIELEMENTENABLED,
    0x49d2f9cf, 0x1f5e, 0x11d7, 0xa6, 0xd3, 0x00, 0x06, 0x5b, 0x84, 0x43, 0x5c);

DEFINE_GUID(JOVQO_GUID_TFCAT_TIPCAP_INPUTMODECOMPARTMENT,
    0xccf05dd7, 0x4a87, 0x11d7, 0xa6, 0xe2, 0x00, 0x06, 0x5b, 0x84, 0x43, 0x5c);

DEFINE_GUID(JOVQO_GUID_TFCAT_TIPCAP_COMLESS,
    0x364215d9, 0x75bc, 0x11d7, 0xa6, 0xef, 0x00, 0x06, 0x5b, 0x84, 0x43, 0x5c);

DEFINE_GUID(JOVQO_GUID_TFCAT_TIPCAP_IMMERSIVESUPPORT,
    0x13a016df, 0x560b, 0x46cd, 0x94, 0x7a, 0x4c, 0x3a, 0xf1, 0xe0, 0xe3, 0x5d);

DEFINE_GUID(JOVQO_GUID_TFCAT_TIPCAP_SYSTRAYSUPPORT,
    0x25504fb4, 0x7bab, 0x4bc1, 0x9c, 0x69, 0xcf, 0x81, 0x89, 0x0f, 0x0e, 0xf5);

// Windows 10/11 Taskbar Input Mode Icon Item GUID
DEFINE_GUID(JOVQO_GUID_LBI_INPUTMODE,
    0x2c77a81e, 0x41cc, 0x4178, 0xa3, 0xa7, 0x5f, 0x8a, 0x98, 0x75, 0x68, 0xe6);

#ifndef TF_CLIENTID_NULL
#define TF_CLIENTID_NULL ((TfClientId)0)
#endif
#ifndef TF_INVALID_GUIDATOM
#define TF_INVALID_GUIDATOM ((TfGuidAtom)0)
#endif

// ITfTextInputProcessorEx ({6e4e2102-f9cd-433d-b496-303ce03a6507})
DEFINE_GUID(JOVQO_IID_ITfTextInputProcessorEx,
    0x6e4e2102, 0xf9cd, 0x433d, 0xb4, 0x96, 0x30, 0x3c, 0xe0, 0x3a, 0x65, 0x07);

struct IJovqoTfTextInputProcessorEx : public ITfTextInputProcessor {
    virtual HRESULT STDMETHODCALLTYPE ActivateEx(ITfThreadMgr *ptim, TfClientId tid, DWORD dwFlags) = 0;
};

// ITfDisplayAttributeProvider ({fee47777-163c-4769-996a-6e9c50ad8f54})
DEFINE_GUID(JOVQO_IID_ITfDisplayAttributeProvider,
    0xfee47777, 0x163c, 0x4769, 0x99, 0x6a, 0x6e, 0x9c, 0x50, 0xad, 0x8f, 0x54);

struct IJovqoTfDisplayAttributeProvider : public IUnknown {
    virtual HRESULT STDMETHODCALLTYPE EnumDisplayAttributeInfo(IEnumTfDisplayAttributeInfo **ppEnum) = 0;
    virtual HRESULT STDMETHODCALLTYPE GetDisplayAttributeInfo(REFGUID guid, ITfDisplayAttributeInfo **ppInfo) = 0;
};

// ITfMenu ({6f8a98e4-aaa0-4f15-8c5b-07e0df0a3dd8})
DEFINE_GUID(JOVQO_IID_ITfMenu,
    0x6f8a98e4, 0xaaa0, 0x4f15, 0x8c, 0x5b, 0x07, 0xe0, 0xdf, 0x0a, 0x3d, 0xd8);

struct IJovqoTfMenu : public IUnknown {
    virtual HRESULT STDMETHODCALLTYPE AddMenuItem(
        UINT uId, DWORD dwFlags, HBITMAP hbmp, HBITMAP hbmpMask,
        const WCHAR *pch, ULONG cch, IJovqoTfMenu **ppMenu) = 0;
};

// ITfLangBarItemButton ({28c7f1d0-de25-11d2-afdd-00105a2799b5})
DEFINE_GUID(JOVQO_IID_ITfLangBarItemButton,
    0x28c7f1d0, 0xde25, 0x11d2, 0xaf, 0xdd, 0x00, 0x10, 0x5a, 0x27, 0x99, 0xb5);

typedef enum _JOVQO_TfLBIClick {
    JOVQO_TF_LBI_CLK_RIGHT = 1,
    JOVQO_TF_LBI_CLK_LEFT  = 2
} JOVQO_TfLBIClick;

struct IJovqoTfLangBarItemButton : public ITfLangBarItem {
    virtual HRESULT STDMETHODCALLTYPE OnClick(JOVQO_TfLBIClick click, POINT pt, const RECT *prcArea) = 0;
    virtual HRESULT STDMETHODCALLTYPE InitMenu(IJovqoTfMenu *pMenu) = 0;
    virtual HRESULT STDMETHODCALLTYPE OnMenuSelect(UINT wID) = 0;
    virtual HRESULT STDMETHODCALLTYPE GetIcon(HICON *phIcon) = 0;
    virtual HRESULT STDMETHODCALLTYPE GetText(BSTR *pbstrText) = 0;
};

// Global DLL instance & ref count helpers
extern HINSTANCE g_hInst;
extern LONG g_cDllRef;
inline void DllAddRef() { InterlockedIncrement(&g_cDllRef); }
inline void DllRelease() { InterlockedDecrement(&g_cDllRef); }

// Named Pipe path shared with JOVQO-IME.exe daemon (AppContainer-accessible)
#define JOVQO_PIPE_NAME L"\\\\.\\pipe\\JOVQO_IME_IPC"
#define JOVQO_IME_DESC  L"JOVQO 中文输入法"
#define JOVQO_LANG_ID   MAKELANGID(LANG_CHINESE, SUBLANG_CHINESE_SIMPLIFIED)
