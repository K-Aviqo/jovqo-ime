# JOVQO 中文输入法 v1.1.0 (Windows TSF 系统级输入法)

> **母品牌**：JOVQO  
> **作者**：JOVQO  
> **系统架构**：Windows Text Services Framework (TSF) 原生系统级 COM Text Service（x64 + x86 WoW64）+ Go 引擎服务（命名管道 IPC，零键盘钩子、零 `SendInput` 模拟）  
> **主题视觉**：界面深松绿 + 金（Deep Green）  
> **隐私承诺**：架构级零遥测（Zero Telemetry），默认 100% 离线本地运行  
> **开源授权**：GNU GPL v3.0 or later（详见根目录与发行包内的 `LICENSE` 及 `THIRD_PARTY_LICENSES.md`）

---

## Windows TSF 系统级架构说明

JOVQO 采用与 Windows 微软拼音、小狼毫（Rime/Weasel）一致的正规 **TSF 进程内文本服务架构**：

1. **`JOVQO-TSF-x64.dll` & `JOVQO-TSF-x86.dll`**（C++17 原生 Windows COM DLL，零外部运行库依赖）：
   - 实现完整 TSF 接口：`ITfTextInputProcessorEx`、`ITfKeyEventSink`、`ITfCompositionSink`、`ITfThreadMgrEventSink`、`ITfDisplayAttributeProvider`、`ITfLangBarItemButton`（`GUID_LBI_INPUTMODE` 任务栏中/英切换按钮）及 `ITfEditSession`。
   - 注册至系统简体中文（`0x0804`）输入法配置，并声明 `GUID_TFCAT_TIPCAP_IMMERSIVESUPPORT`、`GUID_TFCAT_TIPCAP_SYSTRAYSUPPORT`、`GUID_TFCAT_TIPCAP_SECUREMODE` 等 Windows 10/11 现代分类，**支持在 Windows 设置 → 时间和语言 → 语言和区域中启用/管理，按 `Win+Space` 原生切换，并在记事本、Edge、Chrome、Word、VSCode、UWP 应用与 32 位 WoW64 应用中直接输入**。
   - 通过 `ITfContextView::GetTextExt` 获取精确光标坐标，渲染深绿无焦点悬浮候选框（`WS_EX_LAYERED | WS_EX_NOACTIVATE`），并支持鼠标点选。
2. **`JOVQO-IME.exe`**（Go 1.24 零依赖后台词库引擎与界面控制中心）：
   - 通过支持 AppContainer/UWP 访问的 Windows 命名管道 `\\.\pipe\JOVQO_IME_IPC` 为所有应用进程内的 TSF DLL 提供 <1ms 候选词、整句、联想、标点、手写/语音/表情/剪贴板推送服务。
   - 手写板、语音输入、表情面板、剪贴板历史点击上屏时，通过 TSF 待上屏队列由活动应用的 `ITfInsertAtSelection::InsertTextAtSelection` 原生写入文档，无任何模拟按键。

---

## 注册与安装方式（Windows 10 / 11）

### 方式一：一键安装并注册为系统输入法（推荐）
1. 解压 `JOVQO-IME-Windows-x64.zip`。
2. 右键或双击运行 **`install.bat`**（会自动请求 UAC 管理员权限）。
   - 自动部署至 `C:\Program Files\JOVQO-IME` 并授予 UWP/AppContainer 读取权限（`S-1-15-2-1`）。
   - 自动调用 64 位与 32 位 `regsvr32.exe` 注册 `JOVQO-TSF-x64.dll` 与 `JOVQO-TSF-x86.dll`（同时调用 `input.dll!InstallLayoutOrTip` 即时生效）。
   - **默认不强制开启开机自启**：安装过程询问是否可选开启登录自启（默认 `N`），且随时可在设置中一键开启、一键撤销并清理全部 5 类自启残留（HKCU/HKLM Run、启动文件夹、计划任务、服务）及即时核验无残留。
   - **云候选严格默认关闭**：首次安装、旧版升级迁移与恢复默认设置后均保持关闭（零外联）；开启前明示上传内容、服务方与用途并需主动同意，关闭即停零预连零重试。
   - 支持 **简体中文 / English** 一键无残留双语切换；隐私说明见 [PRIVACY.md](./PRIVACY.md)，自测报告见 [SELF_TEST_REPORT.md](./SELF_TEST_REPORT.md)。
3. 按 **`Win + Space`** 在任务栏输入法列表中切换至 **「JOVQO 中文输入法」**（或在 *Windows 设置 → 时间和语言 → 语言和区域 → 中文(简体) → 键盘* 中查看/管理）。

### 方式二：就地注册 / 手动命令行注册
- 解压后运行 **`register_tsf.bat`**（管理员权限）即可在当前目录直接注册；注销请运行 **`unregister_tsf.bat`**。
- 手动注册命令（管理员命令行）：
  ```bat
  icacls "C:\Program Files\JOVQO-IME" /grant "*S-1-15-2-1:(OI)(CI)(RX)"
  %SystemRoot%\System32\regsvr32.exe /s "C:\Program Files\JOVQO-IME\JOVQO-TSF-x64.dll"
  %SystemRoot%\SysWOW64\regsvr32.exe /s "C:\Program Files\JOVQO-IME\JOVQO-TSF-x86.dll"
  ```
- 卸载请运行 **`uninstall.bat`**（自动执行 `regsvr32 /u` 注销 TSF 并清理安装目录）。

---

## 核心功能一览

- **拼音 / 双拼 / 五笔**：60,118 条简体拼音（Viterbi 整句 + 简拼 + `'` 分隔）、5 套双拼（小鹤/自然码/微软/搜狗/智能ABC + 实时键位图）、五笔86（55,000 条）与五笔98（52,000 条）+ `z` 万能键反查 + 五笔拼音混输
- **智能联想 / 模糊音 / 纠错 / 中英混输**：14,000 组 Bigram 联想、12 项独立模糊音、倒置/漏键/邻键纠错、14,000 英文词表混输与数字后智能标点
- **多模态输入**：10,000 汉字笔画模板手写板、语音输入（Web Speech + 口述标点 + 离线 Whisper）、8 分类表情与颜文字、系统剪贴板历史（自动过滤密钥）、动态宏快捷短语
- **云词库 & 加密词库同步**：5 大领域离线包 + 可选在线云候选；AES-256-GCM 加密 `.jovqo` 备份、本地网盘目录双向合并与 WebDAV 同步
- **深绿皮肤 & 隐私模式零遥测**：4 套松金预设 + 透明度/模糊/字号/横竖排自定义；一键隐私模式（`Ctrl+Shift+P`）停学词、停剪贴板、阻断外联，附实时网络零遥测审计仪

---

## 快捷键（TSF 原生）

| 快捷键 | 功能 |
|---|---|
| `Win + Space` | Windows 系统输入法切换（选择 JOVQO 中文输入法） |
| `Shift`（轻按） | 切换 中文 / 英文 输入状态（同步更新任务栏中/英图标） |
| `Space` / `1-9` | 上屏高亮候选 / 按编号选词 |
| `Enter` / `Esc` | 上屏原始英文编码 / 取消组合 |
| `-` / `=` 或 `,` / `.` | 候选词翻页 |
| `Ctrl + Shift + P` | 开启 / 关闭 **隐私模式（零遥测）** |
| `Ctrl + Shift + H` / `M` / `E` / `V` | 分别打开 **手写 / 语音 / 表情 / 剪贴板** 面板 |

---

## 从源码编译

需要 Go 1.24+ 及 MinGW-w64 (`x86_64-w64-mingw32-g++`, `i686-w64-mingw32-g++`, `windres`)：

```bash
# 一键编译 x64/x86 TSF DLL、Windows 可执行文件并打包
bash scripts/package_windows.sh

# 运行全套单元测试与集成测试
go test -v ./...
```

---

## 开源协议与词库归属

本项目整体以 **GNU General Public License v3.0 or later (GPL-3.0-or-later)** 授权发布。内置词库编译自以下开源项目，完整来源、作者归属与授权条文均见 [LICENSE](./LICENSE) 与 [THIRD_PARTY_LICENSES.md](./THIRD_PARTY_LICENSES.md)：

- **拼音词库**：`rime-pinyin-simp`（Apache-2.0，衍生自 Android AOSP PinyinIME）与 `libime`（LGPL-2.1-or-later）
- **五笔86 码表**：`rime-wubi`（LGPL-3.0，基于王永民五笔86规则）
- **五笔98 码表**：`fcitx5-table-extra` / `fcitx5-table-wubi98`（GPL-3.0-or-later / 数据公有领域声明）
- **汉字笔画库**：`rime-stroke`（LGPL-3.0，源自 CNS11643 全字庫与北大中文论坛）
- **表情映射**：`rime-emoji`（LGPL-3.0）
- **英文词表**：SCOWL / `wamerican`（SCOWL Permissive License & Moby Words II Public Domain）
