@echo off
chcp 65001 >nul
title JOVQO TSF 就地注销（当前目录）

net session >nul 2>&1
if %errorlevel% neq 0 (
    powershell -NoProfile -Command "Start-Process -FilePath '%~f0' -Verb RunAs"
    exit /b 0
)

taskkill /F /IM JOVQO-IME.exe >nul 2>&1
if exist "%~dp0JOVQO-TSF-x64.dll" "%SystemRoot%\System32\regsvr32.exe" /u /s "%~dp0JOVQO-TSF-x64.dll"
if exist "%~dp0JOVQO-TSF-x86.dll" if exist "%SystemRoot%\SysWOW64\regsvr32.exe" (
    "%SystemRoot%\SysWOW64\regsvr32.exe" /u /s "%~dp0JOVQO-TSF-x86.dll"
)
echo ✅ 已注销当前目录的 JOVQO TSF 系统级输入法。
pause
