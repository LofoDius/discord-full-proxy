param([string]$WinDivertArchive)

$ErrorActionPreference = 'Stop'
$engineCommit = '9525a73a3bbaef347c655dc3d987d8598595a6de'
$driverHash = '63cb41763bb4b20f600b6de04e991a9c2be73279e317d4d82f237b150c5f3f15'
$work = Join-Path $PSScriptRoot '.cache\build'
$dist = Join-Path $PSScriptRoot 'dist'
$engine = Join-Path $work 'ProxyBridge'
$null = New-Item -ItemType Directory -Force -Path $work, $dist

function Invoke-Checked {
    param([string]$Program, [string[]]$Arguments)
    & $Program @Arguments
    if ($LASTEXITCODE -ne 0) { throw "$Program exited with code $LASTEXITCODE" }
}

if (!(Test-Path -LiteralPath (Join-Path $engine '.git'))) {
    Invoke-Checked git.exe @('init', '-q', $engine)
}
$head = & git.exe -C $engine rev-parse --verify -q HEAD
if ($head -ne $engineCommit) {
    Invoke-Checked git.exe @('-c', 'http.sslBackend=openssl', '-C', $engine, 'fetch',
        '--depth=1', 'https://github.com/InterceptSuite/ProxyBridge.git', $engineCommit)
    Invoke-Checked git.exe @('-C', $engine, 'checkout', '--quiet', '--detach', $engineCommit)
}

if (!$WinDivertArchive) {
    $WinDivertArchive = Join-Path $work 'WinDivert-2.2.2-A.zip'
    if (!(Test-Path -LiteralPath $WinDivertArchive)) {
        $download = "$WinDivertArchive.download"
        Invoke-WebRequest -UseBasicParsing -Uri 'https://github.com/basil00/WinDivert/releases/download/v2.2.2/WinDivert-2.2.2-A.zip' -OutFile $download
        Move-Item -LiteralPath $download -Destination $WinDivertArchive
    }
}
$inputZip = (Resolve-Path -LiteralPath $WinDivertArchive).Path
$stream = [IO.File]::OpenRead($inputZip)
$sha = [Security.Cryptography.SHA256]::Create()
try {
    $actual = ([BitConverter]::ToString($sha.ComputeHash($stream))).Replace('-', '')
} finally {
    $sha.Dispose()
    $stream.Dispose()
}
if ($actual -ne $driverHash) { throw 'WinDivert archive SHA-256 mismatch.' }

Add-Type -AssemblyName System.IO.Compression.FileSystem
$sdk = Join-Path $work 'WinDivert-2.2.2-A'
if (!(Test-Path -LiteralPath (Join-Path $sdk 'x64\WinDivert.dll'))) {
    [IO.Compression.ZipFile]::ExtractToDirectory($inputZip, $work)
}

$original = Join-Path $engine 'Windows\src'
$src = Join-Path $work 'src'
$null = New-Item -ItemType Directory -Force -Path $src
Copy-Item -Path (Join-Path $original '*.c'), (Join-Path $original '*.h') -Destination $src -Force

function Replace-EngineText {
    param([string]$File, [string]$Before, [string]$After)
    $path = Join-Path $src $File
    $newline = [string][char]10
    $crlf = [string][char]13 + $newline
    $content = [IO.File]::ReadAllText($path).Replace($crlf, $newline)
    $Before = $Before.Replace($crlf, $newline)
    $After = $After.Replace($crlf, $newline)
    if (!$content.Contains($Before)) { throw "Engine patch did not apply to $File" }
    [IO.File]::WriteAllText($path, $content.Replace($Before, $After))
}

# Our installer owns the two port-scoped firewall rules.
Replace-EngineText 'ProxyBridge.c' 'g_fw_thread = CreateThread(NULL, 0, fw_ensure_thread, NULL, 0, NULL);' '(void)fw_ensure_thread;'
# A matched rule whose proxy configuration cannot be used must drop the connection.
Replace-EngineText 'pb_proxy.c' "cfg->port == 0) return RULE_ACTION_DIRECT;" "cfg->port == 0) return RULE_ACTION_BLOCK;"
Replace-EngineText 'pb_proxy.c' "cfg->type != PROXY_TYPE_SOCKS5) return RULE_ACTION_DIRECT;" "cfg->type != PROXY_TYPE_SOCKS5) return RULE_ACTION_BLOCK;"
Replace-EngineText 'pb_relay.c' 'SOL_SOCKET, SO_REUSEADDR' 'SOL_SOCKET, SO_EXCLUSIVEADDRUSE'
Replace-EngineText 'pb_udp.c' 'SOL_SOCKET, SO_REUSEADDR' 'SOL_SOCKET, SO_EXCLUSIVEADDRUSE'
$sleep = 'Sleep(500);' + [Environment]::NewLine + [Environment]::NewLine + '    // "not impostor"'
$listenerCheck = @'
Sleep(500);
    if (WaitForSingleObject(proxy_thread, 0) != WAIT_TIMEOUT ||
        udp_relay_thread == NULL || WaitForSingleObject(udp_relay_thread, 0) != WAIT_TIMEOUT)
    {
        log_message("discord-full-proxy could not open both local relay ports (TCP 34010 and UDP 34011).");
        running = FALSE;
        return FALSE;
    }

    // "not impostor"
'@
Replace-EngineText 'ProxyBridge.c' $sleep $listenerCheck.TrimEnd()

$files = @(Get-ChildItem -LiteralPath $src -Filter '*.c' -File | ForEach-Object FullName)
$libPath = Join-Path $sdk 'x64'
$includePath = Join-Path $sdk 'include'
$output = Join-Path $dist 'ProxyBridgeCore.dll'
$vswhere = Join-Path ${env:ProgramFiles(x86)} 'Microsoft Visual Studio\Installer\vswhere.exe'
if ($env:VSCMD_ARG_TGT_ARCH -ne 'x64' -or !(Get-Command cl.exe -ErrorAction SilentlyContinue)) {
    if (!(Test-Path -LiteralPath $vswhere)) { throw 'Install Visual Studio Build Tools with Desktop development with C++.' }
    $vs = & $vswhere -latest -products '*' -requires Microsoft.VisualStudio.Component.VC.Tools.x86.x64 -property installationPath
    if (!$vs) { throw 'Visual Studio x64 C++ Build Tools were not found.' }
    Import-Module (Join-Path $vs 'Common7\Tools\Microsoft.VisualStudio.DevShell.dll')
    Enter-VsDevShell -VsInstallPath $vs -SkipAutomaticLocation -DevCmdArguments '-arch=x64 -host_arch=x64'
}
Push-Location $work
try {
    Invoke-Checked cl.exe (@('/nologo', '/O2', '/MT', '/LD', '/GS', '/guard:cf',
        '/D_WIN32_WINNT=0x0601', '/DPROXYBRIDGE_EXPORTS', "/I$includePath") + $files +
        @('/link', '/DYNAMICBASE', '/NXCOMPAT', "/LIBPATH:$libPath", 'WinDivert.lib',
            'ws2_32.lib', 'iphlpapi.lib', 'advapi32.lib', "/OUT:$output"))
} finally {
    Pop-Location
}
$csharp = Join-Path $env:SystemRoot 'Microsoft.NET\Framework64\v4.0.30319\csc.exe'
Invoke-Checked $csharp @('/nologo', '/target:winexe', '/platform:x64', '/optimize+', '/codepage:65001',
    '/reference:System.Windows.Forms.dll', '/reference:System.Drawing.dll', '/reference:System.Web.Extensions.dll',
    "/win32manifest:$(Join-Path $PSScriptRoot 'gui\Setup.manifest')", "/out:$(Join-Path $dist 'discord-full-proxy-setup.exe')",
    (Join-Path $PSScriptRoot 'gui\Setup.cs'))

Push-Location $PSScriptRoot
try {
    $env:GOOS = 'windows'
    $env:GOARCH = 'amd64'
    $env:CGO_ENABLED = '0'
    Invoke-Checked go.exe @('build', '-trimpath', '-o', (Join-Path $dist 'discord-full-proxy.exe'), '.')
    $goRoot = & go.exe env GOROOT
    $xSys = & go.exe list -m -f '{{.Dir}}' golang.org/x/sys
    if ($LASTEXITCODE -ne 0 -or !$xSys) { throw 'Could not locate the golang.org/x/sys module.' }
} finally {
    Pop-Location
}
Copy-Item -LiteralPath (Join-Path $libPath 'WinDivert.dll'), (Join-Path $libPath 'WinDivert64.sys') -Destination $dist -Force
Copy-Item -LiteralPath (Join-Path $engine 'LICENSE') -Destination (Join-Path $dist 'ProxyBridge-LICENSE.txt') -Force
Copy-Item -LiteralPath (Join-Path $sdk 'LICENSE') -Destination (Join-Path $dist 'WinDivert-LICENSE.txt') -Force
Copy-Item -LiteralPath (Join-Path $goRoot 'LICENSE') -Destination (Join-Path $dist 'Go-LICENSE.txt') -Force
Copy-Item -LiteralPath (Join-Path $xSys 'LICENSE') -Destination (Join-Path $dist 'x-sys-LICENSE.txt') -Force
Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'install.ps1'), (Join-Path $PSScriptRoot 'uninstall.ps1') -Destination $dist -Force
Write-Host "Built $dist"
