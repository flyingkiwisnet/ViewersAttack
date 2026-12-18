@echo off
setlocal
cd /d "%~dp0"
if not exist "Relay\bin\ViewerLoad.exe" (
    pushd Relay
    go build -o bin\ViewerLoad.exe ./cmd/loadtest
    if errorlevel 1 (
        popd
        echo Could not build the load tester. Install Go or use a prebuilt ViewerLoad.exe.
        pause
        exit /b 1
    )
    popd
)
"Relay\bin\ViewerLoad.exe" %*
set "result=%errorlevel%"
if "%~1"=="" pause
exit /b %result%
