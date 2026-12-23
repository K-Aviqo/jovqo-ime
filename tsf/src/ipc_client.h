#pragma once

#include <string>
#include <vector>

struct JovqoCandidate {
    std::wstring text;
    std::wstring hint;
    std::wstring badge;
    std::wstring code;
    int consumeLen = 0;
};

struct JovqoQueryResp {
    bool ok = false;
    std::wstring displayCode;
    std::wstring modeLabel;
    bool chineseMode = true;
    bool fullWidthPunc = true;
    bool privacyMode = false;
    bool verticalLayout = false;
    int candidateCount = 7;
    int fontSize = 20;
    int borderRadius = 16;
    double glassOpacity = 0.82;
    std::wstring preset;
    std::vector<JovqoCandidate> candidates;
};

struct JovqoStatusResp {
    bool ok = false;
    bool enabled = true;
    bool chineseMode = true;
    bool fullWidthPunc = true;
    bool privacyMode = false;
    bool shuangpinSemicolon = false;
    std::wstring modeLabel;
};

class JovqoIpcClient {
public:
    JovqoIpcClient();

    JovqoStatusResp GetStatus();
    JovqoQueryResp Query(const std::string &rawInput);
    void Commit(const std::wstring &prevText, const std::wstring &word, const std::wstring &code);
    std::wstring Punctuation(char ch, const std::wstring &prevChar);
    JovqoStatusResp ToggleLang();
    JovqoStatusResp TogglePrivacy();
    void OpenPanel(const std::string &tab);
    std::wstring PollPendingCommit();

    static std::string WideToUtf8(const std::wstring &w);
    static std::wstring Utf8ToWide(const std::string &s);

private:
    bool CallPipe(const std::string &reqLine, std::string &respLine);
    void EnsureDaemonRunning();

    DWORD lastLaunchAttemptTick_ = 0;
};
