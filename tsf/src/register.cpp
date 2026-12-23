#include "tsf_defs.h"

#include <string>

namespace {

const GUID *const kJovqoCategories[] = {
    &GUID_TFCAT_TIP_KEYBOARD,
    &GUID_TFCAT_DISPLAYATTRIBUTEPROVIDER,
    &JOVQO_GUID_TFCAT_TIPCAP_SECUREMODE,
    &JOVQO_GUID_TFCAT_TIPCAP_UIELEMENTENABLED,
    &JOVQO_GUID_TFCAT_TIPCAP_INPUTMODECOMPARTMENT,
    &JOVQO_GUID_TFCAT_TIPCAP_COMLESS,
    &JOVQO_GUID_TFCAT_TIPCAP_IMMERSIVESUPPORT,
    &JOVQO_GUID_TFCAT_TIPCAP_SYSTRAYSUPPORT,
};

std::wstring ClsidToRegPath() {
    WCHAR guidStr[64] = {};
    StringFromGUID2(CLSID_JovqoTextService, guidStr, 64);
    return std::wstring(L"CLSID\\") + guidStr;
}

HRESULT RegisterComServer() {
    WCHAR dllPath[MAX_PATH] = {};
    if (!GetModuleFileNameW(g_hInst, dllPath, MAX_PATH)) {
        return HRESULT_FROM_WIN32(GetLastError());
    }

    std::wstring clsidKeyPath = ClsidToRegPath();
    HKEY hKey = nullptr;
    LONG rc = RegCreateKeyExW(HKEY_CLASSES_ROOT, clsidKeyPath.c_str(), 0, nullptr,
                              REG_OPTION_NON_VOLATILE, KEY_WRITE, nullptr, &hKey, nullptr);
    if (rc != ERROR_SUCCESS) return HRESULT_FROM_WIN32(rc);

    RegSetValueExW(hKey, nullptr, 0, REG_SZ,
                   reinterpret_cast<const BYTE *>(JOVQO_IME_DESC),
                   static_cast<DWORD>((wcslen(JOVQO_IME_DESC) + 1) * sizeof(WCHAR)));

    HKEY hInproc = nullptr;
    rc = RegCreateKeyExW(hKey, L"InprocServer32", 0, nullptr,
                         REG_OPTION_NON_VOLATILE, KEY_WRITE, nullptr, &hInproc, nullptr);
    if (rc == ERROR_SUCCESS) {
        RegSetValueExW(hInproc, nullptr, 0, REG_SZ,
                       reinterpret_cast<const BYTE *>(dllPath),
                       static_cast<DWORD>((wcslen(dllPath) + 1) * sizeof(WCHAR)));
        const WCHAR model[] = L"Apartment";
        RegSetValueExW(hInproc, L"ThreadingModel", 0, REG_SZ,
                       reinterpret_cast<const BYTE *>(model), sizeof(model));
        RegCloseKey(hInproc);
    }
    RegCloseKey(hKey);
    return HRESULT_FROM_WIN32(rc);
}

void UnregisterComServer() {
    std::wstring clsidKeyPath = ClsidToRegPath();
    std::wstring inprocPath = clsidKeyPath + L"\\InprocServer32";
    RegDeleteKeyW(HKEY_CLASSES_ROOT, inprocPath.c_str());
    RegDeleteKeyW(HKEY_CLASSES_ROOT, clsidKeyPath.c_str());
}

HRESULT RegisterTsfProfileAndCategories() {
    WCHAR dllPath[MAX_PATH] = {};
    if (!GetModuleFileNameW(g_hInst, dllPath, MAX_PATH)) {
        return HRESULT_FROM_WIN32(GetLastError());
    }

    ITfInputProcessorProfileMgr *profMgr = nullptr;
    HRESULT hr = CoCreateInstance(CLSID_TF_InputProcessorProfiles, nullptr, CLSCTX_INPROC_SERVER,
                                  IID_ITfInputProcessorProfileMgr, reinterpret_cast<void **>(&profMgr));
    if (FAILED(hr) || !profMgr) return hr;

    // Register as an enabled Chinese (Simplified) Windows 10/11 System Input Method!
    hr = profMgr->RegisterProfile(
        CLSID_JovqoTextService,
        JOVQO_LANG_ID,
        GUID_JovqoProfile,
        JOVQO_IME_DESC,
        static_cast<ULONG>(wcslen(JOVQO_IME_DESC)),
        dllPath,
        static_cast<ULONG>(wcslen(dllPath)),
        0, // First icon resource (ID 1) embedded in the DLL
        nullptr,
        0,
        TRUE, // Enabled by default in Windows Settings -> Language -> Keyboards
        0);
    profMgr->Release();
    if (FAILED(hr)) return hr;

    ITfCategoryMgr *catMgr = nullptr;
    hr = CoCreateInstance(CLSID_TF_CategoryMgr, nullptr, CLSCTX_INPROC_SERVER,
                          IID_ITfCategoryMgr, reinterpret_cast<void **>(&catMgr));
    if (FAILED(hr) || !catMgr) return hr;

    for (const GUID *cat : kJovqoCategories) {
        catMgr->RegisterCategory(CLSID_JovqoTextService, *cat, CLSID_JovqoTextService);
    }
    catMgr->Release();
    return S_OK;
}

void UnregisterTsfProfileAndCategories() {
    ITfCategoryMgr *catMgr = nullptr;
    if (SUCCEEDED(CoCreateInstance(CLSID_TF_CategoryMgr, nullptr, CLSCTX_INPROC_SERVER,
                                   IID_ITfCategoryMgr, reinterpret_cast<void **>(&catMgr))) && catMgr) {
        for (const GUID *cat : kJovqoCategories) {
            catMgr->UnregisterCategory(CLSID_JovqoTextService, *cat, CLSID_JovqoTextService);
        }
        catMgr->Release();
    }

    ITfInputProcessorProfileMgr *profMgr = nullptr;
    if (SUCCEEDED(CoCreateInstance(CLSID_TF_InputProcessorProfiles, nullptr, CLSCTX_INPROC_SERVER,
                                   IID_ITfInputProcessorProfileMgr, reinterpret_cast<void **>(&profMgr))) && profMgr) {
        profMgr->UnregisterProfile(CLSID_JovqoTextService, JOVQO_LANG_ID, GUID_JovqoProfile, 0);
        profMgr->Release();
    }
}

void CallInstallLayoutOrTip(bool install) {
    // Official Windows 10/11 TIP descriptor: <LangID>:<CLSID><ProfileGUID>
    const WCHAR kTipDesc[] =
        L"0804:{8B5E42C1-9F3A-4E7D-A218-6C9F1A04E7B2}{8B5E42C2-9F3A-4E7D-A218-6C9F1A04E7B2}";
    HMODULE hInput = LoadLibraryW(L"input.dll");
    if (!hInput) return;
    typedef BOOL(WINAPI *PFN_InstallLayoutOrTip)(LPCWSTR psz, DWORD dwFlags);
    auto fn = reinterpret_cast<PFN_InstallLayoutOrTip>(GetProcAddress(hInput, "InstallLayoutOrTip"));
    if (fn) {
        const DWORD kIlotUninstall = 0x00000001;
        fn(kTipDesc, install ? 0 : kIlotUninstall);
    }
    FreeLibrary(hInput);
}

} // namespace

STDAPI DllRegisterServer(void) {
    HRESULT coHr = CoInitializeEx(nullptr, COINIT_APARTMENTTHREADED);
    HRESULT hr = RegisterComServer();
    if (SUCCEEDED(hr)) {
        hr = RegisterTsfProfileAndCategories();
        if (SUCCEEDED(hr)) {
            CallInstallLayoutOrTip(true);
        }
    }
    if (SUCCEEDED(coHr)) CoUninitialize();
    return hr;
}

STDAPI DllUnregisterServer(void) {
    HRESULT coHr = CoInitializeEx(nullptr, COINIT_APARTMENTTHREADED);
    CallInstallLayoutOrTip(false);
    UnregisterTsfProfileAndCategories();
    UnregisterComServer();
    if (SUCCEEDED(coHr)) CoUninitialize();
    return S_OK;
}
