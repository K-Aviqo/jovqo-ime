@echo off
chcp 65001 >nul
setlocal
title JOVQO 中文输入法 · Windows TSF 安全卸载

net session >nul 2>&1
if %errorlevel% neq 0 (
    echo 正在请求管理员权限以注销 Windows TSF 系统级输入法并清理全部残留...
    powershell -NoProfile -Command "Start-Process -FilePath '%~f0' -Verb RunAs"
    exit /b 0
)

echo ============================================================
echo   JOVQO 中文输入法 · 注销 TSF 并彻底清理全部自启残留
echo ============================================================
echo.

set "INSTALL_DIR=%ProgramFiles%\JOVQO-IME"

echo [1/4] 正在停止 JOVQO 后台服务...
taskkill /F /IM JOVQO-IME.exe >nul 2>&1
taskkill /F /IM JOVQO-IME-Console.exe >nul 2>&1

echo [2/4] 正在注销 64 位与 32 位 Windows TSF COM DLL...
if exist "%INSTALL_DIR%\JOVQO-TSF-x64.dll" (
    "%SystemRoot%\System32\regsvr32.exe" /u /s "%INSTALL_DIR%\JOVQO-TSF-x64.dll"
)
if exist "%INSTALL_DIR%\JOVQO-TSF-x86.dll" if exist "%SystemRoot%\SysWOW64\regsvr32.exe" (
    "%SystemRoot%\SysWOW64\regsvr32.exe" /u /s "%INSTALL_DIR%\JOVQO-TSF-x86.dll"
)

echo [3/4] 正在清理全部 5 类自启残留（HKCU/HKLM 注册表、启动文件夹、计划任务、服务）与桌面快捷方式...
reg delete "HKCU\Software\Microsoft\Windows\CurrentVersion\Run" /v "JOVQO_IME" /f >nul 2>&1
reg delete "HKLM\Software\Microsoft\Windows\CurrentVersion\Run" /v "JOVQO_IME" /f >nul 2>&1
del /F /Q "%APPDATA%\Microsoft\Windows\Start Menu\Programs\Startup\JOVQO-IME.lnk" >nul 2>&1
del /F /Q "%APPDATA%\Microsoft\Windows\Start Menu\Programs\Startup\JOVQO 中文输入法.lnk" >nul 2>&1
del /F /Q "%ProgramData%\Microsoft\Windows\Start Menu\Programs\Startup\JOVQO-IME.lnk" >nul 2>&1
del /F /Q "%ProgramData%\Microsoft\Windows\Start Menu\Programs\Startup\JOVQO 中文输入法.lnk" >nul 2>&1
schtasks /Delete /TN "JOVQO_IME_AutoStart" /F >nul 2>&1
sc stop JOVQO_IME_Service >nul 2>&1
sc delete JOVQO_IME_Service >nul 2>&1
del /F /Q "%USERPROFILE%\Desktop\JOVQO 中文输入法.lnk" >nul 2>&1

echo [4/4] 正在清理安装目录（若有应用仍占用 DLL，注销/重启后可删除）...
if exist "%INSTALL_DIR%" rmdir /S /Q "%INSTALL_DIR%" 2>nul

echo.
echo ✅ JOVQO TSF 系统级输入法已注销完成，全部自启残留已清理完毕。
echo    个人词库保留在 %%APPDATA%%\JOVQO-IME（如需彻底清除可手动删除）。
echo.
pause
