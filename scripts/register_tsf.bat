@echo off
chcp 65001 >nul
title JOVQO TSF 就地注册（当前目录）

net session >nul 2>&1
if %errorlevel% neq 0 (
    powershell -NoProfile -Command "Start-Process -FilePath '%~f0' -Verb RunAs"
    exit /b 0
)

icacls "%~dp0." /grant "*S-1-15-2-1:(OI)(CI)(RX)" >nul 2>&1
"%SystemRoot%\System32\regsvr32.exe" /s "%~dp0JOVQO-TSF-x64.dll"
if exist "%SystemRoot%\SysWOW64\regsvr32.exe" (
    "%SystemRoot%\SysWOW64\regsvr32.exe" /s "%~dp0JOVQO-TSF-x86.dll"
)
start "" "%~dp0JOVQO-IME.exe"
echo ✅ 已在当前目录注册 JOVQO TSF 系统级输入法，请按 Win+Space 切换使用！
pause
