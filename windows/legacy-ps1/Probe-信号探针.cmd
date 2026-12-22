@echo off
chcp 65001 >nul
title UURemoteGuard - Signal Probe (Ctrl+C to exit)
echo.
echo  == UURemoteGuard signal probe ==
echo  Live table: pid / cpu / udp / tcp / baseline / extra / score
echo  Idle should be: udp=0, tcp around baseline. Controlled: udp^>0 and/or tcp^>baseline.
echo  Press Ctrl+C to exit probe.
echo.
powershell.exe -NoProfile -ExecutionPolicy Bypass -STA -File "%~dp0UURemoteGuard.ps1" -Probe
pause
