@echo off
setlocal
set "VA_PUBLIC_ORIGIN="
set "VA_PORT=47831"
if not defined VA_DEV_MODE set "VA_DEV_MODE=1"
cd /d "%~dp0Relay"
if not exist "bin\go" mkdir "bin\go"
go build -trimpath -o "bin\go\viewers-attack.exe" .
if errorlevel 1 (
    pause
    exit /b 1
)
"bin\go\viewers-attack.exe"
if errorlevel 1 pause
