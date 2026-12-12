param([switch]$ProxySettingsFromStdin)

$ErrorActionPreference = 'Stop'
$identity = [Security.Principal.WindowsIdentity]::GetCurrent()
$principal = New-Object Security.Principal.WindowsPrincipal($identity)
if (!$principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
    throw 'Open PowerShell as Administrator and run install.ps1 again.'
}
if (![Environment]::Is64BitProcess) {
    throw 'discord-full-proxy requires 64-bit Windows and 64-bit PowerShell.'
}

$name = 'DiscordFullProxy'
$root = Join-Path ([Environment]::GetFolderPath('ProgramFiles')) 'discord-full-proxy'
$config = Join-Path $root 'config'
$exeName = 'discord-full-proxy.exe'
$exe = Join-Path $root $exeName
$serviceCommand = '"' + $exe + '" service'
$serviceKey = "HKLM:\SYSTEM\CurrentControlSet\Services\$name"
$eventKey = "HKLM:\SYSTEM\CurrentControlSet\Services\EventLog\Application\$name"
$files = $exeName, 'ProxyBridgeCore.dll', 'WinDivert.dll', 'WinDivert64.sys',
    'ProxyBridge-LICENSE.txt', 'WinDivert-LICENSE.txt', 'Go-LICENSE.txt', 'x-sys-LICENSE.txt'
$system = Join-Path $env:SystemRoot 'System32'

function Invoke-Checked {
    param([string]$Program, [string[]]$Arguments)
    & $Program @Arguments
    if ($LASTEXITCODE -ne 0) { throw "$Program exited with code $LASTEXITCODE" }
}

function Start-Drover {
    Start-Service -Name $name
    (Get-Service -Name $name).WaitForStatus('Running', [TimeSpan]::FromSeconds(30))
}

function Invoke-Configure {
    if (!$ProxySettingsFromStdin) {
        Invoke-Checked $exe @('configure')
        return
    }

    $startInfo = New-Object Diagnostics.ProcessStartInfo
    $startInfo.FileName = $exe
    $startInfo.Arguments = 'configure-stdin'
    $startInfo.UseShellExecute = $false
    $startInfo.CreateNoWindow = $true
    $startInfo.RedirectStandardInput = $true
    $startInfo.RedirectStandardOutput = $true
    $startInfo.RedirectStandardError = $true
    $process = [Diagnostics.Process]::Start($startInfo)
    try {
        $stdout = $process.StandardOutput.ReadToEndAsync()
        $stderr = $process.StandardError.ReadToEndAsync()
        $inputStream = [Console]::OpenStandardInput()
        try {
            $inputStream.CopyTo($process.StandardInput.BaseStream)
        } finally {
            $inputStream.Dispose()
            $process.StandardInput.BaseStream.Close()
        }
        $process.WaitForExit()
        if ($process.ExitCode -ne 0) {
            throw ($stderr.GetAwaiter().GetResult().Trim())
        }
        Write-Host ($stdout.GetAwaiter().GetResult().Trim())
    } finally {
        $process.Dispose()
    }
}

if (Test-Path -LiteralPath $serviceKey) {
    if ((Get-ItemProperty -LiteralPath $serviceKey).ImagePath -ne $serviceCommand) {
        throw 'A service with this name points to another installation.'
    }
    $settings = Join-Path $config 'settings.json'
    $backup = Join-Path $config ('settings-' + [Guid]::NewGuid().ToString('N') + '.bak')
    Copy-Item -LiteralPath $settings -Destination $backup
    try {
        Invoke-Configure
        try {
            Stop-Service -Name $name
            Start-Drover
        } catch {
            Stop-Service -Name $name -ErrorAction SilentlyContinue
            Copy-Item -LiteralPath $backup -Destination $settings -Force
            Start-Drover
            throw
        }
    } finally {
        Remove-Item -LiteralPath $backup -ErrorAction SilentlyContinue
    }
    Write-Host 'discord-full-proxy is running with the new proxy. Restart Discord completely.'
    return
}

if ((Test-Path -LiteralPath $root) -or (Test-Path -LiteralPath $eventKey)) {
    throw 'An earlier installation is present. Run uninstall.ps1 before installing again.'
}
foreach ($file in $files) {
    if (!(Test-Path -LiteralPath (Join-Path $PSScriptRoot $file) -PathType Leaf)) {
        throw "Missing $file. Run install.ps1 from the built dist directory."
    }
}

$null = New-Item -ItemType Directory -Path $root
try {
    $null = New-Item -ItemType Directory -Path $config
    # Keep the SOCKS5 credentials readable only by SYSTEM and local administrators.
    Invoke-Checked (Join-Path $system 'icacls.exe') @($config, '/inheritance:r', '/grant:r',
        '*S-1-5-18:(OI)(CI)F', '*S-1-5-32-544:(OI)(CI)F')
    foreach ($file in $files) {
        Copy-Item -LiteralPath (Join-Path $PSScriptRoot $file) -Destination $root
    }
    Invoke-Configure
    Invoke-Checked $exe @('register-eventlog')
    $null = New-Service -Name $name -BinaryPathName $serviceCommand -DisplayName 'discord-full-proxy' -StartupType Automatic
    Invoke-Checked (Join-Path $system 'sc.exe') @('failure', $name, 'reset=', '86400',
        'actions=', 'restart/5000/restart/5000/restart/30000')
    Invoke-Checked (Join-Path $system 'sc.exe') @('failureflag', $name, '1')
    foreach ($relay in @(@{ Protocol = 'TCP'; Port = 34010 }, @{ Protocol = 'UDP'; Port = 34011 })) {
        $rule = "$name-Relay-$($relay.Protocol)"
        $ruleArgs = @{ Name = $rule; DisplayName = "discord-full-proxy $($relay.Protocol) relay"; Direction = 'Inbound';
            Action = 'Allow'; Program = $exe; Protocol = $relay.Protocol; LocalPort = $relay.Port; Profile = 'Any' }
        $null = New-NetFirewallRule @ruleArgs
    }
    Start-Drover
} catch {
    & (Join-Path $PSScriptRoot 'uninstall.ps1')
    throw
}
Write-Host 'discord-full-proxy is running and will start automatically with Windows. Restart Discord completely.'
