@echo off
chcp 65001 >nul
setlocal enabledelayedexpansion
title JOVQO 中文输入法 v1.1.5 · Windows TSF 系统级安装向导 (JOVQO)

:: Auto-elevate to Administrator (required for COM/TSF HKLM registration & Program Files install)
net session >nul 2>&1
if %errorlevel% neq 0 (
    echo 正在请求管理员权限以注册 Windows TSF 系统级输入法...
    powershell -NoProfile -Command "Start-Process -FilePath '%~f0' -Verb RunAs"
    exit /b 0
)

echo ============================================================
echo   JOVQO 中文输入法 v1.1.5 · Windows TSF 系统级输入法
echo   母品牌: JOVQO   ^|   JOVQO   ^|   深绿
echo   默认策略: 零遥测 · 云候选默认关闭 · 开机自启默认不开启
echo ============================================================
echo.

set "INSTALL_DIR=%ProgramFiles%\JOVQO-IME"

echo [1/6] 正在停止旧版后台服务（如有）...
taskkill /F /IM JOVQO-IME.exe >nul 2>&1
taskkill /F /IM JOVQO-IME-Console.exe >nul 2>&1

echo [2/6] 正在部署程序、TSF 组件与隐私/授权文档至: %INSTALL_DIR%
if not exist "%INSTALL_DIR%" mkdir "%INSTALL_DIR%"
copy /Y "%~dp0JOVQO-IME.exe" "%INSTALL_DIR%\JOVQO-IME.exe" >nul
copy /Y "%~dp0JOVQO-IME-Console.exe" "%INSTALL_DIR%\JOVQO-IME-Console.exe" >nul
copy /Y "%~dp0JOVQO-TSF-x64.dll" "%INSTALL_DIR%\JOVQO-TSF-x64.dll" >nul
copy /Y "%~dp0JOVQO-TSF-x86.dll" "%INSTALL_DIR%\JOVQO-TSF-x86.dll" >nul
if exist "%~dp0jovqo.ico" copy /Y "%~dp0jovqo.ico" "%INSTALL_DIR%\jovqo.ico" >nul
if exist "%~dp0LICENSE" copy /Y "%~dp0LICENSE" "%INSTALL_DIR%\LICENSE" >nul
if exist "%~dp0THIRD_PARTY_LICENSES.md" copy /Y "%~dp0THIRD_PARTY_LICENSES.md" "%INSTALL_DIR%\THIRD_PARTY_LICENSES.md" >nul
if exist "%~dp0PRIVACY.md" copy /Y "%~dp0PRIVACY.md" "%INSTALL_DIR%\PRIVACY.md" >nul
if exist "%~dp0SELF_TEST_REPORT.md" copy /Y "%~dp0SELF_TEST_REPORT.md" "%INSTALL_DIR%\SELF_TEST_REPORT.md" >nul
if exist "%~dp0README.md" copy /Y "%~dp0README.md" "%INSTALL_DIR%\README.md" >nul
if exist "%~dp0uninstall.bat" copy /Y "%~dp0uninstall.bat" "%INSTALL_DIR%\uninstall.bat" >nul

echo [3/6] 正在配置 UWP/AppContainer 读取权限（兼容 Win11 记事本/Edge/设置/搜索）...
icacls "%INSTALL_DIR%" /grant "*S-1-15-2-1:(OI)(CI)(RX)" >nul 2>&1

echo [4/6] 正在向 Windows Text Services Framework (TSF) 注册 64 位与 32 位输入法 DLL...
"%SystemRoot%\System32\regsvr32.exe" /s "%INSTALL_DIR%\JOVQO-TSF-x64.dll"
if %errorlevel% neq 0 (
    echo [错误] 注册 64 位 JOVQO-TSF-x64.dll 失败（错误码: %errorlevel%）。
    pause
    exit /b 1
)
if exist "%SystemRoot%\SysWOW64\regsvr32.exe" (
    "%SystemRoot%\SysWOW64\regsvr32.exe" /s "%INSTALL_DIR%\JOVQO-TSF-x86.dll"
)

echo [5/6] 正在创建桌面快捷方式（默认不强制开启开机自启）...
powershell -NoProfile -Command "$ws = New-Object -ComObject WScript.Shell; $sc = $ws.CreateShortcut([Environment]::GetFolderPath('Desktop') + '\JOVQO 中文输入法.lnk'); $sc.TargetPath = '%INSTALL_DIR%\JOVQO-IME.exe'; $sc.WorkingDirectory = '%INSTALL_DIR%'; $sc.Description = 'JOVQO 中文输入法 (Windows TSF 系统级 · JOVQO)'; $sc.Save()"

set "ENABLE_AUTOSTART=N"
if /I "%~1"=="--enable-autostart" (
    set "ENABLE_AUTOSTART=Y"
) else (
    echo.
    set /p "ENABLE_AUTOSTART=是否可选开启登录自启？[y/N]（默认 N 不开启，随时可在设置中开启或一键撤销）: "
)
if /I "%ENABLE_AUTOSTART%"=="Y" (
    reg add "HKCU\Software\Microsoft\Windows\CurrentVersion\Run" /v "JOVQO_IME" /t REG_SZ /d "\"%INSTALL_DIR%\JOVQO-IME.exe\" --minimized" /f >nul
    echo   [已可选开启] 已写入 HKCU Run 自启项，可随时在设置中一键撤销并核验无残留。
) else (
    reg delete "HKCU\Software\Microsoft\Windows\CurrentVersion\Run" /v "JOVQO_IME" /f >nul 2>&1
    echo   [默认关闭] 未写入任何开机/登录自启项。
)

echo [6/6] 正在启动 JOVQO 后台引擎服务与控制中心...
start "" "%INSTALL_DIR%\JOVQO-IME.exe"

echo.
echo ============================================================
echo   ✅ 安装并注册成功！JOVQO 已成为 Windows 系统级中文输入法！
echo.
echo   隐私与自启状态：
echo     - 云候选/联网候选：默认关闭（零外联），仅主动阅读明示并勾选同意后开启
echo     - 开机/登录自启：默认不强制开启，可随时在设置页一键撤销并验证无残留
echo     - 按 Win + Space 即可在系统输入法列表中切换至「JOVQO 中文输入法」
echo ============================================================
echo.
pause
