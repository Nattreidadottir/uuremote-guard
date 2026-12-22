@echo off
chcp 65001 >nul
title UURemoteGuard - Demo (8s, silent)
powershell.exe -NoProfile -ExecutionPolicy Bypass -STA -File "%~dp0UURemoteGuard.ps1" -Demo
pause
