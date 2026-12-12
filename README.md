# discord-full-proxy

[English](README.en.md)

Служба для Windows 10/11 x64. Перенаправляет TCP и UDP настольного Discord через один SOCKS5-прокси. В правила входят Discord, PTB, Canary и Development, включая `Update.exe` внутри стандартных каталогов Discord. У других приложений свои обычные маршруты. После установки Discord запускается через привычный ярлык.

## Установка

Соберите проект по инструкции ниже, чтобы получить папку `dist` с установщиком.

1. Если в Discord остался старый Discord Drover, удалите его через его установщик. При ручной установке уберите добавленные им `version.dll` и `drover.ini` из каталога Discord.
2. Откройте `dist\discord-full-proxy-setup.exe` двойным щелчком и подтвердите запрос Windows на права администратора.
3. По умолчанию окно открывается на русском. Язык можно сменить в списке слева внизу. Заполните **Хост** и **Порт**. Например, `127.0.0.1` и `1080`. Поля **Логин** и **Пароль** нужны только для прокси с авторизацией. Нажмите **Установить**. Установщик проверит TCP CONNECT до `discord.com:443` и ответ SOCKS5 на UDP ASSOCIATE, запустит службу и включит её автозапуск.
4. Полностью закройте Discord через меню в трее и запустите снова. После этого запускайте его как обычно.


## Проверка и управление

Чтобы сменить прокси, введите новые параметры и снова нажмите **Установить**. Чтобы удалить службу и настройки, нажмите **Удалить**. Настройки хранятся в `%ProgramFiles%\discord-full-proxy\config\settings.json`. Каталог доступен администраторам и SYSTEM.

Из PowerShell администратора можно проверить состояние службы, SOCKS5 и журнал запуска:

```powershell
Get-Service DiscordFullProxy
& "$env:ProgramFiles\discord-full-proxy\discord-full-proxy.exe" check
Get-WinEvent -FilterHashtable @{LogName='Application'; ProviderName='DiscordFullProxy'} -MaxEvents 20
```

Команда `check` дополнительно отправляет UDP-запрос к `1.1.1.1:53` через прокси. Если прокси блокирует публичный DNS, этот тест может завершиться ошибкой даже при рабочем голосовом трафике. Чтобы проверить именно перехват Discord, при активной службе откройте Discord и войдите в голосовой канал. В журнале SOCKS5 должны появиться TCP-соединения Discord и UDP-датаграммы голосового канала. Проверьте отправку и приём звука.

Установка и удаление из PowerShell администратора:

```powershell
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\dist\install.ps1
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\dist\uninstall.ps1
```

## Границы перехвата

Правила действуют на соединения, которые WinDivert и сетевое ядро сопоставили с процессами Discord. Если выбранный SOCKS5 разрывает соединение, совпавший поток завершится ошибкой, а UDP-реле будет повторять попытки подключения. При остановленной службе, а также если ядро не смогло определить процесс, возможен прямой выход. Системные DNS-запросы от службы Windows, служебный локальный трафик вроде multicast/DHCP и трафик вкладки Discord в браузере находятся за границей этих правил. [Механизм перехвата ProxyBridge](https://github.com/InterceptSuite/ProxyBridge/tree/9525a73a3bbaef347c655dc3d987d8598595a6de/Windows)

## Сборка

Нужны Git, Go 1.24 или новее и Visual Studio Build Tools с компонентами C++ x64 и Windows SDK. Запускать сборку можно без прав администратора.

```powershell
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\build.ps1
go test ./...
```

Сборка скачивает исходники ProxyBridge по фиксированному коммиту и архив WinDivert 2.2.2, проверяет SHA-256 архива и складывает комплект с лицензиями в `dist`. Можно передать локальный архив через `-WinDivertArchive`. [Релиз WinDivert](https://github.com/basil00/WinDivert/releases/tag/v2.2.2)
