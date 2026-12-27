@echo off
rem Opens VS Code and starts the ServerHub backend, web client and mobile app
rem in one Windows Terminal tab (split panes). Without Windows Terminal, each
rem one opens in its own window.
rem
rem Usage:
rem   dev.bat
rem   dev.bat -Agent                    also run the server agent (uses agent\.env)
rem   dev.bat -MobilePlatform android   open the app on Android (or: web)
rem   dev.bat -NoMobile
rem   dev.bat -NoVSCode
rem   dev.bat -DatabaseUrl "postgres://serverhub:secret@127.0.0.1:5432/serverhub?sslmode=disable"
rem
rem Postgres must already be running. Without -DatabaseUrl, server\.env is used.

powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0scripts\dev-terminals.ps1" %*
set "EXIT_CODE=%ERRORLEVEL%"
if not "%EXIT_CODE%"=="0" pause
exit /b %EXIT_CODE%
