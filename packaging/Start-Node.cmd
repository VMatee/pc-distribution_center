@echo off
setlocal
if not exist "%~dp0node.json" (
    echo Place your private configuration beside Start-Node.cmd and name it node.json.
    pause
    exit /b 1
)
"%~dp0pc-relay.exe" node "%~dp0node.json"
if errorlevel 1 (
    pause
    exit /b 1
)
