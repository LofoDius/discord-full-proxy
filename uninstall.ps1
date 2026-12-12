$ErrorActionPreference = 'Stop'
$identity = [Security.Principal.WindowsIdentity]::GetCurrent()
$principal = New-Object Security.Principal.WindowsPrincipal($identity)
if (!$principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
    throw 'Open PowerShell as Administrator and run uninstall.ps1 again.'
}

$name = 'DiscordFullProxy'
$root = Join-Path ([Environment]::GetFolderPath('ProgramFiles')) 'discord-full-proxy'
$exeName = 'discord-full-proxy.exe'
$exe = Join-Path $root $exeName
$config = Join-Path $root 'config'
$serviceKey = "HKLM:\SYSTEM\CurrentControlSet\Services\$name"
$eventKey = "HKLM:\SYSTEM\CurrentControlSet\Services\EventLog\Application\$name"

if (Test-Path -LiteralPath $serviceKey) {
    if ((Get-ItemProperty -LiteralPath $serviceKey).ImagePath -ne ('"' + $exe + '" service')) {
        throw 'A service with this name points to another installation.'
    }
    Stop-Service -Name $name
    (Get-Service -Name $name).WaitForStatus('Stopped', [TimeSpan]::FromSeconds(30))
    & (Join-Path $env:SystemRoot 'System32\sc.exe') delete $name
    if ($LASTEXITCODE -ne 0) { throw 'Could not remove the discord-full-proxy service.' }
}
Get-NetFirewallRule -Name "$name-Relay-TCP", "$name-Relay-UDP" -ErrorAction SilentlyContinue |
    Remove-NetFirewallRule
if (Test-Path -LiteralPath $eventKey) {
    Remove-Item -LiteralPath $eventKey -Force
}

function Remove-EmptyDirectory {
    param([string]$Path)
    if ((Test-Path -LiteralPath $Path -PathType Container) -and
        !(Get-ChildItem -LiteralPath $Path -Force | Select-Object -First 1)) {
        Remove-Item -LiteralPath $Path
    }
}

$files = $exeName, 'ProxyBridgeCore.dll', 'WinDivert.dll', 'WinDivert64.sys',
    'ProxyBridge-LICENSE.txt', 'WinDivert-LICENSE.txt', 'Go-LICENSE.txt', 'x-sys-LICENSE.txt', 'config\settings.json'
foreach ($file in $files) {
    $path = Join-Path $root $file
    if (Test-Path -LiteralPath $path -PathType Leaf) {
        Remove-Item -LiteralPath $path -Force
    }
}
Remove-EmptyDirectory $config
Remove-EmptyDirectory $root
Write-Host 'discord-full-proxy service and settings removed.'
