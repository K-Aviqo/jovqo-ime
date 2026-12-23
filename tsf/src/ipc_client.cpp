#include "tsf_defs.h"
#include "ipc_client.h"

#include <cstdlib>
#include <cstring>

namespace {

std::string JsonEscape(const std::string &in) {
    std::string out;
    out.reserve(in.size() + 16);
    for (unsigned char c : in) {
        switch (c) {
            case '"':  out += "\\\""; break;
            case '\\': out += "\\\\"; break;
            case '\b': out += "\\b";  break;
            case '\f': out += "\\f";  break;
            case '\n': out += "\\n";  break;
            case '\r': out += "\\r";  break;
            case '\t': out += "\\t";  break;
            default:
                if (c < 0x20) {
                    char buf[8];
                    wsprintfA(buf, "\\u%04x", c);
                    out += buf;
                } else {
                    out.push_back(static_cast<char>(c));
                }
        }
    }
    return out;
}

// Lightweight UTF-8 JSON helper for known flat/array responses from JOVQO Go daemon.
size_t SkipWs(const std::string &s, size_t i) {
    while (i < s.size() && (s[i] == ' ' || s[i] == '\t' || s[i] == '\r' || s[i] == '\n')) ++i;
    return i;
}

bool ParseJsonStringAt(const std::string &s, size_t &i, std::string &out) {
    i = SkipWs(s, i);
    if (i >= s.size() || s[i] != '"') return false;
    ++i;
    out.clear();
    while (i < s.size()) {
        char c = s[i++];
        if (c == '"') return true;
        if (c == '\\' && i < s.size()) {
            char e = s[i++];
            switch (e) {
                case '"':  out.push_back('"'); break;
                case '\\': out.push_back('\\'); break;
                case '/':  out.push_back('/'); break;
                case 'b':  out.push_back('\b'); break;
                case 'f':  out.push_back('\f'); break;
                case 'n':  out.push_back('\n'); break;
                case 'r':  out.push_back('\r'); break;
                case 't':  out.push_back('\t'); break;
                case 'u':
                    if (i + 4 <= s.size()) {
                        unsigned int cp = 0;
                        for (int k = 0; k < 4; ++k) {
                            char h = s[i + k];
                            cp <<= 4;
                            if (h >= '0' && h <= '9') cp |= (h - '0');
                            else if (h >= 'a' && h <= 'f') cp |= (h - 'a' + 10);
                            else if (h >= 'A' && h <= 'F') cp |= (h - 'A' + 10);
                        }
                        i += 4;
                        if (cp < 0x80) {
                            out.push_back(static_cast<char>(cp));
                        } else if (cp < 0x800) {
                            out.push_back(static_cast<char>(0xC0 | (cp >> 6)));
                            out.push_back(static_cast<char>(0x80 | (cp & 0x3F)));
                        } else {
                            out.push_back(static_cast<char>(0xE0 | (cp >> 12)));
                            out.push_back(static_cast<char>(0x80 | ((cp >> 6) & 0x3F)));
                            out.push_back(static_cast<char>(0x80 | (cp & 0x3F)));
                        }
                    }
                    break;
                default: out.push_back(e); break;
            }
        } else {
            out.push_back(c);
        }
    }
    return false;
}

bool FindKeyValuePos(const std::string &json, const std::string &key, size_t startPos, size_t endPos, size_t &valPos) {
    std::string needle = "\"" + key + "\"";
    size_t pos = startPos;
    while (pos < endPos) {
        pos = json.find(needle, pos);
        if (pos == std::string::npos || pos >= endPos) return false;
        size_t after = SkipWs(json, pos + needle.size());
        if (after < endPos && json[after] == ':') {
            valPos = SkipWs(json, after + 1);
            return valPos < endPos;
        }
        pos += needle.size();
    }
    return false;
}

std::string GetJsonStr(const std::string &json, const std::string &key, size_t start = 0, size_t end = std::string::npos) {
    if (end == std::string::npos) end = json.size();
    size_t v = 0;
    if (!FindKeyValuePos(json, key, start, end, v)) return "";
    std::string out;
    if (ParseJsonStringAt(json, v, out)) return out;
    return "";
}

bool GetJsonBool(const std::string &json, const std::string &key, bool defVal, size_t start = 0, size_t end = std::string::npos) {
    if (end == std::string::npos) end = json.size();
    size_t v = 0;
    if (!FindKeyValuePos(json, key, start, end, v)) return defVal;
    if (json.compare(v, 4, "true") == 0) return true;
    if (json.compare(v, 5, "false") == 0) return false;
    return defVal;
}

int GetJsonInt(const std::string &json, const std::string &key, int defVal, size_t start = 0, size_t end = std::string::npos) {
    if (end == std::string::npos) end = json.size();
    size_t v = 0;
    if (!FindKeyValuePos(json, key, start, end, v)) return defVal;
    return std::atoi(json.c_str() + v);
}

double GetJsonDouble(const std::string &json, const std::string &key, double defVal, size_t start = 0, size_t end = std::string::npos) {
    if (end == std::string::npos) end = json.size();
    size_t v = 0;
    if (!FindKeyValuePos(json, key, start, end, v)) return defVal;
    return std::atof(json.c_str() + v);
}

} // namespace

JovqoIpcClient::JovqoIpcClient() = default;

std::string JovqoIpcClient::WideToUtf8(const std::wstring &w) {
    if (w.empty()) return "";
    int len = WideCharToMultiByte(CP_UTF8, 0, w.data(), static_cast<int>(w.size()), nullptr, 0, nullptr, nullptr);
    if (len <= 0) return "";
    std::string out(static_cast<size_t>(len), '\0');
    WideCharToMultiByte(CP_UTF8, 0, w.data(), static_cast<int>(w.size()), &out[0], len, nullptr, nullptr);
    return out;
}

std::wstring JovqoIpcClient::Utf8ToWide(const std::string &s) {
    if (s.empty()) return L"";
    int len = MultiByteToWideChar(CP_UTF8, 0, s.data(), static_cast<int>(s.size()), nullptr, 0);
    if (len <= 0) return L"";
    std::wstring out(static_cast<size_t>(len), L'\0');
    MultiByteToWideChar(CP_UTF8, 0, s.data(), static_cast<int>(s.size()), &out[0], len);
    return out;
}

void JovqoIpcClient::EnsureDaemonRunning() {
    DWORD now = GetTickCount();
    if (lastLaunchAttemptTick_ != 0 && (now - lastLaunchAttemptTick_) < 4000) {
        return;
    }
    lastLaunchAttemptTick_ = now;

    // Locate JOVQO-IME.exe sitting beside this TSF DLL
    WCHAR dllPath[MAX_PATH] = {};
    if (!GetModuleFileNameW(g_hInst, dllPath, MAX_PATH)) return;
    std::wstring dir(dllPath);
    size_t slash = dir.find_last_of(L"\\/");
    if (slash == std::wstring::npos) return;
    dir.resize(slash + 1);

    std::wstring exePath = dir + L"JOVQO-IME.exe";
    if (GetFileAttributesW(exePath.c_str()) == INVALID_FILE_ATTRIBUTES) {
        return;
    }

    std::wstring cmdLine = L"\"" + exePath + L"\" --minimized";
    STARTUPINFOW si = {};
    si.cb = sizeof(si);
    si.dwFlags = STARTF_USESHOWWINDOW;
    si.wShowWindow = SW_HIDE;
    PROCESS_INFORMATION pi = {};
    if (CreateProcessW(exePath.c_str(), &cmdLine[0], nullptr, nullptr, FALSE,
                       CREATE_NO_WINDOW | DETACHED_PROCESS, nullptr, dir.c_str(), &si, &pi)) {
        CloseHandle(pi.hThread);
        CloseHandle(pi.hProcess);
    }
}

bool JovqoIpcClient::CallPipe(const std::string &reqLine, std::string &respLine) {
    HANDLE hPipe = CreateFileW(
        JOVQO_PIPE_NAME,
        GENERIC_READ | GENERIC_WRITE,
        0,
        nullptr,
        OPEN_EXISTING,
        0,
        nullptr);

    if (hPipe == INVALID_HANDLE_VALUE) {
        DWORD err = GetLastError();
        if (err == ERROR_PIPE_BUSY) {
            if (WaitNamedPipeW(JOVQO_PIPE_NAME, 80)) {
                hPipe = CreateFileW(JOVQO_PIPE_NAME, GENERIC_READ | GENERIC_WRITE, 0, nullptr, OPEN_EXISTING, 0, nullptr);
            }
        } else if (err == ERROR_FILE_NOT_FOUND) {
            EnsureDaemonRunning();
            return false;
        }
    }
    if (hPipe == INVALID_HANDLE_VALUE) {
        return false;
    }

    std::string payload = reqLine + "\n";
    DWORD written = 0;
    BOOL okW = WriteFile(hPipe, payload.data(), static_cast<DWORD>(payload.size()), &written, nullptr);
    if (!okW) {
        CloseHandle(hPipe);
        return false;
    }

    respLine.clear();
    char buf[4096];
    DWORD readBytes = 0;
    while (ReadFile(hPipe, buf, sizeof(buf), &readBytes, nullptr) && readBytes > 0) {
        respLine.append(buf, readBytes);
        size_t nl = respLine.find('\n');
        if (nl != std::string::npos) {
            respLine.resize(nl);
            break;
        }
        if (respLine.size() > 262144) break;
    }
    CloseHandle(hPipe);
    return !respLine.empty();
}

JovqoStatusResp JovqoIpcClient::GetStatus() {
    JovqoStatusResp st;
    std::string resp;
    if (!CallPipe("{\"op\":\"status\"}", resp)) return st;
    st.ok = GetJsonBool(resp, "ok", true);
    st.enabled = GetJsonBool(resp, "enabled", true);
    st.chineseMode = GetJsonBool(resp, "chinese_mode", true);
    st.fullWidthPunc = GetJsonBool(resp, "full_width_punc", true);
    st.privacyMode = GetJsonBool(resp, "privacy_mode", false);
    st.shuangpinSemicolon = GetJsonBool(resp, "shuangpin_semicolon", false);
    st.modeLabel = Utf8ToWide(GetJsonStr(resp, "mode_label"));
    return st;
}

JovqoQueryResp JovqoIpcClient::Query(const std::string &rawInput) {
    JovqoQueryResp out;
    std::string req = "{\"op\":\"query\",\"raw\":\"" + JsonEscape(rawInput) + "\"}";
    std::string resp;
    if (!CallPipe(req, resp)) return out;

    out.ok = true;
    out.displayCode = Utf8ToWide(GetJsonStr(resp, "display_code"));
    out.modeLabel = Utf8ToWide(GetJsonStr(resp, "mode_label"));
    out.chineseMode = GetJsonBool(resp, "chinese_mode", true);
    out.fullWidthPunc = GetJsonBool(resp, "full_width_punc", true);
    out.privacyMode = GetJsonBool(resp, "privacy_mode", false);
    out.verticalLayout = (GetJsonStr(resp, "layout") == "vertical");
    out.candidateCount = GetJsonInt(resp, "candidate_count", 7);
    out.fontSize = GetJsonInt(resp, "font_size", 20);
    out.borderRadius = GetJsonInt(resp, "border_radius", 16);
    out.glassOpacity = GetJsonDouble(resp, "glass_opacity", 0.82);
    out.preset = Utf8ToWide(GetJsonStr(resp, "preset"));

    // Parse "candidates":[{...},{...}]
    size_t arrPos = 0;
    if (FindKeyValuePos(resp, "candidates", 0, resp.size(), arrPos) && resp[arrPos] == '[') {
        size_t i = arrPos + 1;
        while (i < resp.size()) {
            i = SkipWs(resp, i);
            if (i >= resp.size() || resp[i] == ']') break;
            if (resp[i] == ',') { ++i; continue; }
            if (resp[i] != '{') break;
            size_t objStart = i;
            int depth = 0;
            bool inStr = false;
            while (i < resp.size()) {
                char ch = resp[i++];
                if (inStr) {
                    if (ch == '\\' && i < resp.size()) { ++i; continue; }
                    if (ch == '"') inStr = false;
                } else {
                    if (ch == '"') inStr = true;
                    else if (ch == '{') ++depth;
                    else if (ch == '}') {
                        --depth;
                        if (depth == 0) break;
                    }
                }
            }
            size_t objEnd = i;
            JovqoCandidate c;
            c.text = Utf8ToWide(GetJsonStr(resp, "text", objStart, objEnd));
            c.hint = Utf8ToWide(GetJsonStr(resp, "hint", objStart, objEnd));
            c.badge = Utf8ToWide(GetJsonStr(resp, "badge", objStart, objEnd));
            c.code = Utf8ToWide(GetJsonStr(resp, "code", objStart, objEnd));
            c.consumeLen = GetJsonInt(resp, "consume_len", 0, objStart, objEnd);
            if (!c.text.empty()) {
                out.candidates.push_back(std::move(c));
            }
        }
    }
    return out;
}

void JovqoIpcClient::Commit(const std::wstring &prevText, const std::wstring &word, const std::wstring &code) {
    std::string req = "{\"op\":\"commit\",\"prev_text\":\"" + JsonEscape(WideToUtf8(prevText)) +
                      "\",\"word\":\"" + JsonEscape(WideToUtf8(word)) +
                      "\",\"code\":\"" + JsonEscape(WideToUtf8(code)) + "\"}";
    std::string resp;
    CallPipe(req, resp);
}

std::wstring JovqoIpcClient::Punctuation(char ch, const std::wstring &prevChar) {
    std::string cstr(1, ch);
    std::string req = "{\"op\":\"punctuation\",\"char\":\"" + JsonEscape(cstr) +
                      "\",\"prev_char\":\"" + JsonEscape(WideToUtf8(prevChar)) + "\"}";
    std::string resp;
    if (!CallPipe(req, resp)) return Utf8ToWide(cstr);
    std::string out = GetJsonStr(resp, "output");
    if (out.empty()) return Utf8ToWide(cstr);
    return Utf8ToWide(out);
}

JovqoStatusResp JovqoIpcClient::ToggleLang() {
    JovqoStatusResp st;
    std::string resp;
    if (!CallPipe("{\"op\":\"toggle_lang\"}", resp)) return st;
    st.ok = true;
    st.chineseMode = GetJsonBool(resp, "chinese_mode", true);
    st.privacyMode = GetJsonBool(resp, "privacy_mode", false);
    st.modeLabel = Utf8ToWide(GetJsonStr(resp, "mode_label"));
    return st;
}

JovqoStatusResp JovqoIpcClient::TogglePrivacy() {
    JovqoStatusResp st;
    std::string resp;
    if (!CallPipe("{\"op\":\"toggle_privacy\"}", resp)) return st;
    st.ok = true;
    st.chineseMode = GetJsonBool(resp, "chinese_mode", true);
    st.privacyMode = GetJsonBool(resp, "privacy_mode", false);
    st.modeLabel = Utf8ToWide(GetJsonStr(resp, "mode_label"));
    return st;
}

void JovqoIpcClient::OpenPanel(const std::string &tab) {
    std::string req = "{\"op\":\"open_panel\",\"tab\":\"" + JsonEscape(tab) + "\"}";
    std::string resp;
    CallPipe(req, resp);
}

std::wstring JovqoIpcClient::PollPendingCommit() {
    std::string resp;
    if (!CallPipe("{\"op\":\"poll_pending\"}", resp)) return L"";
    return Utf8ToWide(GetJsonStr(resp, "text"));
}
