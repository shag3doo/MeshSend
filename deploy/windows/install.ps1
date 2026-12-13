# MeshSend Windows Installer (Zero-dependency PowerShell installer for CLI)
# Usage: Right-click -> "Run with PowerShell" or run: powershell -ExecutionPolicy Bypass -File .\install.ps1

$ErrorActionPreference = "Stop"

$InstallDir = Join-Path $env:LOCALAPPDATA "Programs\MeshSend"
$SourceExe  = Join-Path $PSScriptRoot "meshsend.exe"
$TargetExe  = Join-Path $InstallDir "meshsend.exe"

if (-not (Test-Path $SourceExe)) {
    throw "meshsend.exe not found next to install.ps1"
}

New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
Copy-Item -Force $SourceExe $TargetExe

# Add InstallDir to User PATH if not already present
$UserPath = [Environment]::GetEnvironmentVariable("Path", "User")
if ([string]::IsNullOrEmpty($UserPath)) {
    [Environment]::SetEnvironmentVariable("Path", $InstallDir, "User")
} elseif ($UserPath.Split(';') -notcontains $InstallDir) {
    [Environment]::SetEnvironmentVariable("Path", "$UserPath;$InstallDir", "User")
}

# Register Explorer right-click "Send with MeshSend" context menu (HKCU, no admin needed)
$RegBase = "HKCU:\Software\Classes\*\shell\MeshSend"
New-Item -Path "$RegBase\command" -Force | Out-Null
Set-ItemProperty -Path $RegBase -Name "(Default)" -Value "Send with MeshSend"
Set-ItemProperty -Path "$RegBase\command" -Name "(Default)" -Value "cmd.exe /k `"`"$TargetExe`" peers && set /p target=Target peer/IP: && `"$TargetExe`" send --to %target% `"%1`"`""

Write-Host ""
Write-Host "MeshSend installed to: $InstallDir" -ForegroundColor Green
Write-Host "Open a new terminal and run:"
Write-Host "  meshsend serve --yes"
Write-Host "  meshsend peers"
Write-Host "  meshsend send --to <peer-or-ip> <file>"
