@echo off
setlocal
if not defined VA_DEV_MODE set "VA_DEV_MODE=1"
cd /d "%~dp0Relay"
dotnet run --project Relay.csproj --configuration Release --no-launch-profile
if errorlevel 1 pause
