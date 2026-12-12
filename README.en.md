# discord-full-proxy

[Русский](README.md)

This Windows 10/11 x64 service routes TCP and UDP traffic from the Discord desktop app through a single SOCKS5 proxy. It covers Discord, PTB, Canary, and Development, including `Update.exe` in the standard Discord directories. Other apps use their usual network routes. After installation, open Discord using your usual shortcut.

## Installation

Follow the build instructions below to create the `dist` folder with the installer.

1. If Discord Drover is still installed, remove it using its installer. If you installed it manually, remove the `version.dll` and `drover.ini` files it added to the Discord directory.
2. Double-click `dist\discord-full-proxy-setup.exe` and approve the Windows administrator prompt.
3. Select **English** from the drop-down in the lower-left corner. Fill in **Host** and **Port**, such as `127.0.0.1` and `1080`. Fill in **Login** and **Password** if your proxy requires authentication. Click **Install**. The installer checks TCP CONNECT to `discord.com:443` and the SOCKS5 UDP ASSOCIATE reply, then starts the service and configures it to start automatically.
4. Quit Discord from the system tray and reopen it. You can then launch Discord as usual.

## Diagnostics and management

To change the proxy, enter the new settings and click **Install** again. To remove the service and its settings, click **Uninstall**. Settings are stored in `%ProgramFiles%\discord-full-proxy\config\settings.json`. Administrators and SYSTEM can access the directory.

You can check the service status, test the SOCKS5 proxy, and review the service log from an elevated PowerShell window.

```powershell
Get-Service DiscordFullProxy
& "$env:ProgramFiles\discord-full-proxy\discord-full-proxy.exe" check
Get-WinEvent -FilterHashtable @{LogName='Application'; ProviderName='DiscordFullProxy'} -MaxEvents 20
```

The `check` command also sends a UDP request to `1.1.1.1:53` through the proxy. This test can fail if the proxy blocks public DNS, even if Discord voice works. To check Discord traffic itself, start Discord while the service is running and join a voice channel. Look for Discord TCP connections and voice UDP datagrams in the SOCKS5 proxy log, then verify that you can both speak and hear others.

You can also install or uninstall from an elevated PowerShell window.

```powershell
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\dist\install.ps1
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\dist\uninstall.ps1
```

## Traffic coverage

The routing rules apply to connections that WinDivert and the networking engine associate with Discord processes. If the SOCKS5 proxy drops a connection, the matched flow fails and the UDP relay keeps trying to reconnect. Traffic can go directly if the service is stopped or if the engine cannot identify the process. System DNS requests made by the Windows DNS Client service, local network traffic such as multicast and DHCP, and Discord browser tabs are outside these rules. [How ProxyBridge intercepts traffic](https://github.com/InterceptSuite/ProxyBridge/tree/9525a73a3bbaef347c655dc3d987d8598595a6de/Windows)

## Build

You need Git, Go 1.24 or newer, and Visual Studio Build Tools with the x64 C++ toolchain and Windows SDK. Administrator privileges are required for installation. You can build from a regular PowerShell window.

```powershell
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\build.ps1
go test ./...
```

The build downloads the ProxyBridge source at a pinned commit and the WinDivert 2.2.2 archive, verifies the archive's SHA-256 hash, and places the installer and license files in `dist`. To use a local archive, pass `-WinDivertArchive`. [WinDivert release](https://github.com/basil00/WinDivert/releases/tag/v2.2.2)
