# JOVQO 隐私与网络透明度说明 / JOVQO Privacy & Network Transparency Statement

> **适用范围 / Scope**：JOVQO 系列产品统一隐私口径（浏览器 / 中文输入法 / 生态组件）— 本文件适用于 **JOVQO 中文输入法（JOVQO Chinese IME，母品牌 JOVQO · JOVQO）**。  
> **版本 / Version**：v1.1.0 | **最后更新 / Last Updated**：2026-12-20

---

## 一、简体中文说明

### 1. 默认外联状态（默认零外联）
- **零遥测、零统计、零后台外联**：JOVQO 中文输入法不包含任何遥测 SDK、使用统计、广告追踪或静默崩溃上报模块。
- **云候选默认关闭**：云候选／云输入及一切联网候选能力在**首次安装、版本升级迁移、以及恢复默认设置后**均严格保持**关闭**状态。
- **本地服务仅回环监听**：桌面控制中心仅绑定 `127.0.0.1` 回环地址；TSF 进程内组件通过本地命名管道 `\\.\pipe\JOVQO_IME_IPC` 与本地引擎通信，不对外暴露网络端口。
- **开机自启默认关闭**：安装器与默认配置均不强制开启登录／开机自启，完全由用户按需选择。

### 2. 数据收集、本地存储与上传边界
- **不收集身份与遥测数据**：不收集设备指纹、账号信息、完整输入历史或应用使用习惯。
- **纯本地存储**：您的配置文件（`config.json`）、自学习词频与联想（`user_dict.json`）、快捷短语与剪贴板历史（`clipboard_history.json`）仅存储于本机 `%APPDATA%\JOVQO-IME\`（或自定义目录）。
- **剪贴板敏感信息自动过滤**：默认自动跳过 API Key、JWT Token、私钥等敏感片段，不写入剪贴板历史。
- **默认零上传**：在未主动开启在线功能前，任何按键、文字、词库或剪贴板数据均不会离开您的设备。

### 3. 第三方服务与主动开启前明示
仅当您在设置中**阅读明示说明、勾选知情同意并明确主动开启**以下可选功能时，才会发起对应的用户主动网络请求：
1. **在线云候选（默认关闭）**
   - **会上传的输入内容**：仅实时发送当前正在输入的拼音／编码片段（不上传已上屏历史、剪贴板或个人文档）。
   - **服务方**：您主动选择的服务方（如 Google Input Tools `inputtools.google.com` 或您自行填写的私有 HTTP 云接口）。
   - **用途**：仅用于实时返回云端候选词建议。
   - **关闭后行为**：一旦关闭云候选或开启隐私模式，**立即中止在途请求并释放全部连接**，不进行后台预连、预取或静默重试。
2. **WebDAV 词库同步（默认未配置）**
   - **会上传的数据**：您主动触发同步时生成的个人词库／短语包（支持本地 AES-256-GCM 端到端加密 `.jovqo` 格式）。
   - **服务方**：仅为您自行填写的 WebDAV 服务器地址。
   - **用途**：仅用于跨设备同步您自己的个人词库与快捷短语。
3. **可选语音识别**
   - 使用本地 Whisper 服务（`http://127.0.0.1:...`）时全程 100% 离线本地处理；若使用浏览器内核 Web Speech 或 Windows 系统听写，则遵循对应浏览器／操作系统自身的语音隐私策略。

### 4. 用户开关、隐私模式与彻底撤销方式
- **一键隐私模式（`Ctrl+Shift+P` 或界面按钮）**：立即停止新词与联想学习、暂停剪贴板历史捕获，并在网络守卫层硬阻断全部外部网络请求（云候选／WebDAV）。
- **实时网络审计日志**：控制中心「液态皮肤与零遥测」页实时展示遥测发包数（恒为 `0`）与全部外联拦截／放行记录。
- **一键关闭云候选／恢复默认设置**：在「云词库与同步」页可一键关闭云候选或恢复出厂默认（云候选自动关闭、开机自启自动撤销）。
- **一键撤销开机自启并验证无残留**：在设置页点击「一键撤销自启并清理残留」，同步清理 `HKCU\...\Run`、`HKLM\...\Run`、用户与公共启动文件夹快捷方式、计划任务与 Windows 服务，并即时校验五项状态均为无残留。
- **一键清除本地记录与彻底卸载**：支持在设置页一键清除本地学习记录与剪贴板历史；运行 `uninstall.bat` 可注销 64/32 位 TSF 系统输入法、清理全部自启残留并移除安装目录。

---

## II. English Statement

### 1. Default Outbound Network Status (Zero Outbound by Default)
- **Zero Telemetry, Zero Analytics, Zero Silent Background Traffic**: JOVQO Chinese IME contains no telemetry SDKs, usage analytics, tracking beacons, or silent crash reporters.
- **Cloud Candidates Strictly OFF by Default**: Cloud candidates / online input suggestions and all network-based candidate features remain **OFF by default** upon fresh installation, version upgrade migration, and reset to defaults.
- **Loopback-Only Local Control**: The Studio UI binds strictly to `127.0.0.1`; the native TSF DLLs communicate locally via Named Pipe `\\.\pipe\JOVQO_IME_IPC` without exposing external ports.
- **Auto-Start Strictly Optional (Default OFF)**: Neither the installer nor factory settings force login/boot auto-start.

### 2. Data Collection, Local Storage & Upload Boundaries
- **No Telemetry or Identity Collection**: No device fingerprinting, account profiling, or typing history collection.
- **Local-Only Persistence**: Configuration (`config.json`), learned word frequencies/bigrams (`user_dict.json`), quick phrases, and clipboard history (`clipboard_history.json`) are stored solely on your local machine under `%APPDATA%\JOVQO-IME\` (or a user-selected directory).
- **Automatic Clipboard Secret Filtering**: API keys, JWT tokens, and private key blocks are skipped automatically before storage.
- **Zero Upload by Default**: No keystrokes, text, dictionaries, or clipboard contents leave your machine unless you explicitly opt into an online feature.

### 3. Third-Party Services & Pre-Activation Disclosure
Outbound network requests occur **only** when you explicitly review the disclosure, grant consent, and activate an optional feature:
1. **Online Cloud Candidates (Default OFF)**
   - **Data Uploaded**: Only the current active pinyin/code fragment being typed (never committed document text or clipboard data).
   - **Service Provider**: Only the provider you explicitly select (e.g., Google Input Tools `inputtools.google.com` or your own custom HTTP endpoint).
   - **Purpose**: Solely to return real-time cloud candidate suggestions.
   - **Immediate Stop on Disable**: Turning off cloud candidates or enabling Privacy Mode immediately cancels in-flight requests and closes idle connections, with **zero background preconnect, zero prefetch, and zero silent retries**.
2. **WebDAV Dictionary Sync (Unconfigured by Default)**
   - **Data Uploaded**: Your user dictionary & quick phrases bundle (supports local AES-256-GCM end-to-end encrypted `.jovqo` format) when you trigger sync.
   - **Service Provider**: Only the WebDAV URL you configure.
   - **Purpose**: Personal cross-device dictionary synchronization.
3. **Optional Voice Input**
   - Local Whisper (`http://127.0.0.1:...`) runs 100% offline. Browser Web Speech or Windows Dictation follows your browser/OS voice privacy policy.

### 4. User Controls, Privacy Mode & Revocation
- **One-Click Privacy Mode (`Ctrl+Shift+P`)**: Immediately pauses word/bigram learning, pauses clipboard capture, and hard-blocks all external network calls (Cloud / WebDAV).
- **Live Zero-Telemetry Network Audit Log**: Real-time verification of telemetry packets sent (`0`) and every blocked/allowed network policy event.
- **One-Click Disable Cloud / Reset to Defaults**: Immediately disables online cloud candidates and resets all defaults.
- **One-Click Revoke Auto-Start & Residual Verification**: Purges all 5 Windows auto-start mechanisms (`HKCU Run`, `HKLM Run`, Startup Folder shortcuts, Scheduled Tasks, Windows Services) and live-verifies zero residuals.
- **Data Wipe & Clean Uninstall**: One-click wipe of local learned history and clipboard entries; `uninstall.bat` unregisters both x64/x86 TSF DLLs, cleans all auto-start residuals, and removes program files.
