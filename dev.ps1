<#
.SYNOPSIS
Opens VS Code and starts the ServerHub backend, web client and mobile app.
Wrapper around scripts/dev-terminals.ps1, which lists the options.
.EXAMPLE
.\dev.ps1 -NoMobile
.EXAMPLE
.\dev.ps1 -Agent -MobilePlatform android
#>
& (Join-Path $PSScriptRoot 'scripts\dev-terminals.ps1') @args
exit $LASTEXITCODE
