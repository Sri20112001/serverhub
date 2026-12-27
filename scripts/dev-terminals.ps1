<#
.SYNOPSIS
Opens VS Code and starts the ServerHub dev processes in split panes of one
Windows Terminal tab, or in separate windows if Windows Terminal is missing.

.DESCRIPTION
Backend  server\  air (or "go run" without air)  http://localhost:4000
Client   client\  npm run dev                    http://localhost:6540/server-hub/
Mobile   mobile\  npx expo start                 API address comes from mobile\.env
Agent    agent\   only with -Agent               settings come from agent\.env

Postgres must already be running.

.PARAMETER DatabaseUrl
Overrides DATABASE_URL from server\.env for this backend run.
.PARAMETER MobilePlatform
Opens the mobile app on "android" or "web". Default: only start Expo.
#>
[CmdletBinding()]
param(
    [string]$DatabaseUrl,
    [ValidateSet('android', 'web')]
    [string]$MobilePlatform,
    [switch]$Agent,
    [switch]$NoMobile,
    [switch]$NoVSCode
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot

function Test-Tool([string]$Name) {
    return [bool](Get-Command $Name -ErrorAction SilentlyContinue)
}

function ConvertTo-Literal([string]$Text) {
    return "'" + $Text.Replace("'", "''") + "'"
}

# --- Checks: stop with a clear message before opening any window ---
$problems = @()
if (-not (Test-Tool 'go')) { $problems += "'go' was not found on PATH. Install Go first." }
if (-not (Test-Tool 'npm')) { $problems += "'npm' was not found on PATH. Install Node.js first." }

$needed = @('server\go.mod', 'client\package.json')
if (-not $NoMobile) { $needed += 'mobile\package.json' }
if ($Agent) { $needed += 'agent\go.mod', 'agent\.env' }
foreach ($file in $needed) {
    if (-not (Test-Path -LiteralPath (Join-Path $root $file))) { $problems += "$file was not found in $root." }
}
if (-not (Test-Path -LiteralPath (Join-Path $root 'server\.env'))) {
    Write-Host 'WARNING: server\.env was not found. The backend needs JWT_SECRET, ADMIN_PASSWORD and DATABASE_URL.' -ForegroundColor Yellow
}
if ($problems.Count -gt 0) {
    $problems | ForEach-Object { Write-Host "ERROR: $_" -ForegroundColor Red }
    exit 1
}

# --- What to run in each pane ---
$npmInstall = 'if (-not (Test-Path node_modules)) { npm.cmd install }; '

function Get-GoCommand([string]$Folder, [string]$Package) {
    $config = Join-Path $root "$Folder\.air.toml"
    if ((Test-Tool 'air') -and (Test-Path -LiteralPath $config)) { return 'air' }
    Write-Host "${Folder}: no live reload (air or $Folder\.air.toml is missing), using 'go run'." -ForegroundColor Yellow
    return "go run $Package"
}

$backend = Get-GoCommand 'server' './cmd/server'
if ($DatabaseUrl) { $backend = "`$env:DATABASE_URL = $(ConvertTo-Literal $DatabaseUrl); $backend" }

$expo = 'npx.cmd expo start'
if ($MobilePlatform) { $expo += " --$MobilePlatform" }

$panes = @(
    @{ Title = 'Backend'; Folder = 'server'; Command = $backend; Split = '' }
    @{ Title = 'Client'; Folder = 'client'; Command = $npmInstall + 'npm.cmd run dev'; Split = 'split-pane -V' }
)
if (-not $NoMobile) {
    $panes += @{ Title = 'Mobile'; Folder = 'mobile'; Command = $npmInstall + $expo; Split = 'split-pane -H' }
}
if ($Agent) {
    # Goes under the backend, in the left half.
    $panes += @{ Title = 'Agent'; Folder = 'agent'; Command = (Get-GoCommand 'agent' '.'); Split = 'move-focus left ; split-pane -H' }
}

# Encoded, so spaces, quotes and semicolons survive Windows Terminal's parsing.
function Get-ShellArguments($Pane) {
    $script = "`$Host.UI.RawUI.WindowTitle = 'ServerHub $($Pane.Title)'; $($Pane.Command)"
    $encoded = [Convert]::ToBase64String([Text.Encoding]::Unicode.GetBytes($script))
    return "-NoLogo -NoExit -ExecutionPolicy Bypass -EncodedCommand $encoded"
}

# --- Launch ---
if (-not $NoVSCode) {
    if (Test-Tool 'code') { & code $root }
    else { Write-Host "WARNING: 'code' is not on PATH, skipping VS Code." -ForegroundColor Yellow }
}

if (Test-Tool 'wt.exe') {
    $parts = foreach ($pane in $panes) {
        $action = if ($pane.Split) { $pane.Split } else { 'new-tab' }
        $folder = Join-Path $root $pane.Folder
        "$action --title `"ServerHub $($pane.Title)`" -d `"$folder`" powershell.exe $(Get-ShellArguments $pane)"
    }
    Start-Process -FilePath 'wt.exe' -ArgumentList ('-w new ' + ($parts -join ' ; '))
}
else {
    Write-Host 'Windows Terminal was not found, opening separate windows.' -ForegroundColor Yellow
    foreach ($pane in $panes) {
        Start-Process -FilePath 'powershell.exe' -WorkingDirectory (Join-Path $root $pane.Folder) -ArgumentList (Get-ShellArguments $pane)
    }
}

Write-Host "Started: $(($panes | ForEach-Object { $_.Title }) -join ', ')"
Write-Host 'Backend: http://localhost:4000/health'
Write-Host 'Client:  http://localhost:6540/server-hub/'
exit 0
