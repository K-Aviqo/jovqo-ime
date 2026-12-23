# JOVQO 中文输入法 v1.1.0 自测报告 / Self-Test Report

> **产品 / Product**：JOVQO 中文输入法（Windows TSF 系统级输入法）  
> **母品牌 / Brand**：JOVQO | **作者 / Author**：JOVQO  
> **测试日期 / Date**：2026-12-20

---

## 1. 测试环境 / Test Environment

| 项目 | 版本 / 规格 |
|---|---|
| 宿主机 OS | Linux x86_64 (Ubuntu 24.04 DevBox, Kernel `6.18.65`) |
| Go 编译器 | `go1.24.3 linux/amd64` (`CGO_ENABLED=0` 交叉编译 `windows/amd64`) |
| MinGW-w64 (64-bit) | `x86_64-w64-mingw32-g++ (GCC) 13-win32` + `windres` |
| MinGW-w64 (32-bit) | `i686-w64-mingw32-g++ (GCC) 13-win32` + `windres` |
| 浏览器自动化 | Python `3.12.16` + Playwright `1.65.2` (Headless Chromium) |

---

## 2. 测试命令与步骤 / Test Commands & Procedures

1. **双平台静态分析（Windows + Linux）**
   ```bash
   GOOS=windows GOARCH=amd64 go vet ./...
   GOOS=linux GOARCH=amd64 go vet ./...
   ```
2. **全量 Go 单元与集成测试（13 组测试，含云候选默认关零外联、升级迁移、主动开关、自启撤销零残留与 TSF IPC）**
   ```bash
   go test -count=1 -v ./...
   ```
3. **零模拟输入源码审计**
   ```bash
   rg -n "SetWindowsHookEx|WH_KEYBOARD_LL|SendInput|KEYEVENTF_UNICODE" cmd internal tsf/src
   ```
4. **Windows TSF COM DLL（x64 + x86）交叉编译、PE 导出表与零外部运行库依赖核验**
   ```bash
   bash scripts/package_windows.sh
   file dist/JOVQO-TSF-x64.dll dist/JOVQO-TSF-x86.dll dist/JOVQO-IME.exe
   x86_64-w64-mingw32-objdump -p dist/JOVQO-TSF-x64.dll | grep -E "DLL Name:|Dll(GetClassObject|CanUnloadNow|RegisterServer|UnregisterServer)"
   i686-w64-mingw32-objdump -p dist/JOVQO-TSF-x86.dll | grep -E "DLL Name:|Dll(GetClassObject|CanUnloadNow|RegisterServer|UnregisterServer)"
   ```
5. **Playwright 端到端合规与双语零漏译测试（覆盖 9 大标签页）**
   - 启动 `JOVQO-IME` 本地服务于全新临时数据目录。
   - 验证云候选默认关闭（0 外联）→ 展示上传内容/服务方/用途明示 → 未勾选同意禁止开启 → 勾选同意后主动开启 → 点击「立即关闭云候选并停止外联」立即关闭 → 点击「恢复默认设置」保持关闭。
   - 验证开机自启默认关闭（5 项核验均为无残留）→ 开启自启 → 一键撤销并清理全部残留 → 核验 `VerifiedClean=true`。
   - 点击语言切换按钮切换为 `English`，遍历全部 9 个功能标签页扫描 DOM 文本节点与占位符，确认 **0 处未翻译中文界面残留**；切回 `简体中文`，确认 **0 控制台错误 / 0 JS 异常 / 0 HTTP 错误**。

---

## 3. 测试结果汇总 / Test Summary

| 测试类别 | 总项数 | 通过 | 失败 | 说明 |
|---|---:|---:|---:|---|
| 双平台 `go vet`（`windows/amd64` + `linux/amd64`） | 2 | 2 | 0 | 零警告 |
| Go 核心输入引擎测试（`internal/engine`） | 5 | 5 | 0 | 全拼/Viterbi整句/5套双拼/五笔86&98/模糊音/纠错/混输/短语/表情/联想/隐私禁学词 |
| Go 功能模块测试（`internal/modules`） | 4 | 4 | 0 | 手写识别/剪贴板密钥过滤/AES-256-GCM 同步与 WebDAV 隐私阻断/表情与语音标点 |
| Go TSF 命名管道 IPC 協定测试（`internal/platform`） | 1 | 1 | 0 | `status`/`query`/`punctuation`/`toggle_lang`/`toggle_privacy`/`poll_pending` |
| Go 合规与 HTTP API 集成测试（`internal/server`） | 3 | 3 | 0 | 含 `TestCloudDefaultOffMigrationResetAndImmediateStop`、`TestAutoStartOptionalRevocableAndZeroResidual`、`TestEndToEndHTTPAPI` |
| TSF DLL（x64 & x86）PE 导出/无外部依赖/零模拟审计 | 3 | 3 | 0 | 仅依赖系统内置 DLL；完整导出 4 项 COM 接口；零 `WH_KEYBOARD_LL`/`SendInput` |
| Playwright 端到端合规与 9 页双语零漏译实测 | 5 | 5 | 0 | 云候选默认关、自启撤销核验、中英双语零残留、0 JS/HTTP 错误 |
| **合计** | **23** | **23** | **0** | **100% 通过（宿主机可执行范围）** |

---

## 4. 关键验证证据 / Key Verification Evidence

### 4.1 云候选默认关、升级迁移、主动开启与关闭即停（零预连/零重试）
- **`TestCloudDefaultOffMigrationResetAndImmediateStop` 实测结果（PASS）**：
  - 首次安装：`Cloud.Enabled == false`、`Cloud.OnlineConsent == false`、`Provider == "local_packs"`；使用本地 `httptest.NewServer` 监听云接口，执行 `/api/ime/query` 实测收到 **`0` 次外联请求**。
  - 未勾选同意强制尝试开启：`POST /api/config` 提交 `enabled=true, online_consent=false, provider="custom_http"` 被服务端强制驳回并还原为关闭，外联计数仍为 **`0`**。
  - 主动勾选知情同意开启后：执行 `/api/ime/query` 实测收到精确 **`1` 次单发请求**（无重试、无预连），成功返回云端候选词 `云端实测词`。
  - 关闭云候选后：立即调用 `CloudLexicon.StopAndDisconnect()` 取消全部在途 context、关闭空闲连接（`DisableKeepAlives: true` + `CloseIdleConnections()`）并清空缓存；再次查询全新未缓存拼音，外联总计数保持 `1`（新增 **`0` 次**）。
  - 恢复默认设置（`POST /api/config/reset`）：云候选重置为关闭、知情同意清空、开机自启撤销且核验无残留；后续查询新增 **`0` 次**外联。
  - 升级迁移测试：写入旧版 `v1.0.0` `config.json`（`schema_version` 缺失且 `cloud.enabled=true, provider="custom_http"`），加载后自动迁移至 `SchemaVersion=2` 并强制重置 `Cloud.Enabled=false, OnlineConsent=false, Provider="local_packs"`。

### 4.2 开机自启默认关、可选开启与一键撤销零残留
- **`TestAutoStartOptionalRevocableAndZeroResidual` 实测结果（PASS）**：
  - 初始默认：`enabled=false`、`verified_clean=true`。
  - 主动开启（`POST /api/autostart {"enable":true}`）：`enabled=true`、`verified_clean=false`。
  - 一键撤销（`POST /api/autostart {"enable":false}`）：`enabled=false`、`verified_clean=true`、全部 5 项检测字段（`registry_hkcu_run`、`registry_hklm_run`、`startup_folder_lnk`、`scheduled_task`、`windows_service`）均为 `false`，`last_action="revoked_all_cleaned"`。
- **安装/卸载脚本审计**：
  - `scripts/install.bat` 默认不写入自启项，仅提示 `[y/N]`（默认 `N`），选 `N` 时主动清理可能残留的 `HKCU\...\Run\JOVQO_IME`。
  - `scripts/uninstall.bat` 卸载时同步清理 `HKCU Run`、`HKLM Run`、用户与公共启动文件夹 `.lnk`、计划任务 `JOVQO_IME_AutoStart` 与服务 `JOVQO_IME_Service`。

### 4.3 简体中文 / English 双语零漏译实测
- Playwright 自动切换 `#btnUiLang` 为 `en`，逐一点击并遍历 9 个页面（`sandbox`、`handwriting`、`voice`、`emoji`、`clipboard`、`phrases`、`engine`、`dictsync`、`themeprivacy`），DOM 扫描修复了语言切换瞬间旧语言 Toast 残留的问题（切换时立即清空 `#toastHost`），最终 **9/9 页面 0 处界面文案漏译**，切回 `zh-CN` 同样完整无残留。

---

## 5. 未测项与风险说明 / Untested Items & Risks

由于当前构建与测试环境为 **Linux x86_64 交叉编译宿主机**（无真实 Windows 10/11 桌面会话），以下项目需在 Windows 10/11 实机环境中完成最终冒煙验证：

| 未测项 | 风险等级 | 说明与实机验证步骤 |
|---|---|---|
| `regsvr32` 实机注册 `JOVQO-TSF-x64.dll` / `x86.dll` 与 `input.dll!InstallLayoutOrTip` | 中 | 已验证 PE32+/PE32 格式、4 项 COM 导出与零 MinGW 运行库依赖；请在 Windows 10/11 以管理员运行 `install.bat`，确认 `Win+Space` 列表与「设置→时间和语言→中文(简体)→键盘」中出现「JOVQO 中文输入法」。 |
| UWP/AppContainer 应用（Win11 记事本、Edge、搜索框）实机命名管道连通与 TSF 光标跟随 | 中 | 已在 `pipe_windows.go` 配置 `S-1-15-2-1` (All Application Packages) 低完整性 SDDL，并在 `install.bat` 授予 `%ProgramFiles%\JOVQO-IME` `icacls` 读取权限；建议在 Win11 记事本与 Edge 实测中英文输入及 `ITfContextView::GetTextExt` 候选框定位。 |
| Windows 实机注册表/启动文件夹/计划任务/服务 5 项自启清理实操 | 低 | 已在 `autostart_windows.go` 完整实现 5 项查询与删除并通过 `GOOS=windows go vet` 零警告编译；建议在实机分别执行开启自启→验证→一键撤销→核验 5 项全绿及 `uninstall.bat` 后复查 `reg query`。 |
| Windows SmartScreen 未签名弹窗提示 | 低 | 本交付包为开源未代码签名构建，Windows 首次运行 `.exe`/`.bat` 时可能出现 SmartScreen 提示，选择「仍要运行」即可，或由发行方使用 EV 代码签名证书签名。 |
