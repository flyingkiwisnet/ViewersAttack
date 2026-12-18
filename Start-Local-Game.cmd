@echo off
setlocal
set "VA_PUBLIC_ORIGIN=http://127.0.0.1:47831"
if not defined RimWorldDir exit /b 1
if not exist "%RimWorldDir%\RimWorld.exe" (
    echo Set RimWorldDir to the RimWorld installation folder.
    pause
    exit /b 1
)
tasklist /FI "IMAGENAME eq RimWorld.exe" /NH | findstr /I "RimWorld.exe" >nul
if not errorlevel 1 (
    echo Close RimWorld before starting a local test.
    pause
    exit /b 1
)
start "" /D "%RimWorldDir%" "%RimWorldDir%\RimWorld.exe"
