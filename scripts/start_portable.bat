@echo off
chcp 65001 >nul
if not exist "%~dp0data" mkdir "%~dp0data"
start "" "%~dp0JOVQO-IME.exe" --data-dir "%~dp0data"
