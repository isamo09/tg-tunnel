# Консольная / серверная версия

Скачайте console/server-файл для вашей ОС. При первом запуске создаётся JSON-конфиг: Linux `~/.config/tg-tunnel/server.json` (или XDG_CONFIG_HOME), Windows `%APPDATA%\tg-tunnel\server.json`. Можно указать путь явно:

```bash
./tg-tunnel-server-linux-amd64 -config ./server.json
```

```powershell
.\tg-tunnel-server-windows-amd64.exe -config .\server.json
```

Пример (файл создаётся автоматически; список групп по умолчанию шире):

```json
{
  "mode": "both",
  "port": 1443,
  "webPort": 0,
  "dcIP": "2:149.154.167.220,4:149.154.167.220",
  "tcpFallback": false,
  "noPanel": true,
  "autoUpdate": false,
  "updateChannel": "prerelease",
  "statsInterval": "1m",
  "general": {
    "groups": ["Telegram", "YouTube", "Discord", "Wikipedia", "GitHub"],
    "custom": ["*.example.org"],
    "technique": "records"
  }
}
```

| Поле | Назначение |
|---|---|
| mode | telegram — MTProto, general — HTTP/HTTPS, both — оба, vpn — локальный TUN Windows/Linux/macOS |
| port / webPort | Предпочтительные порты, 0 — автоматически; фактические адреса выводятся при запуске |
| secret | Необязательный 32-символьный hex-секрет MTProto; иначе сохраняется в пользовательских настройках |
| dcIP / tcpFallback | Переопределения адресов DC и разрешение запасного TCP |
| noPanel | Не запускать HTTP-панель |
| autoUpdate / updateChannel | Автообновление (по умолчанию нет); stable / prerelease |
| statsInterval | Период JSON-статистики, 0 выключает |
| general | Группы, домены/IP/CIDR, records / split / direct |
| tunInterface | auto (по умолчанию) или имя существующего Linux TUN |

Флаги CLI явно переопределяют значения JSON в текущем запуске. Редактируйте конфиг при остановленном процессе; правила general из JSON применяются при каждом запуске. Профиль панели хранится рядом как `server.json.profile.json`. Для проверки версии: `-check-update`, для установки — `-update`. При использовании systemd/другого supervisor лучше обновлять вручную, чтобы внешняя политика перезапуска не конфликтовала с автообновлением.

Прокси слушают localhost, панель защищена случайным путём и не предназначена для публикации в интернет.

## Системный TUN (экспериментально)

`mode: "vpn"` использует локальный TUN с IPv4/IPv6 TCP и UDP и той же обработкой TLS по правилам. Это **не удалённый VPN-сервер**: нет WireGuard/OpenVPN-протокола и автоматической настройки маршрутов клиентских устройств. Для автоматической локальной настройки на Windows/Linux/macOS используйте `"tunInterface":"auto"` или оставьте поле пустым; см. [инструкцию](DESKTOP-VPN.md). Нужны права администратора. Не включайте на удалённом сервере через SSH без независимого доступа к консоли. Следующий пример относится только к ручному Linux TUN.

Администратор должен создать доступный процессу TUN и настроить маршрутизацию нужного клиентского трафика, оставляя исходящие сокеты самого процесса на обычном интерфейсе. Не заменяйте маршрут по умолчанию сервера без отдельной policy routing: это может зациклить соединения и оборвать SSH. Пример создания устройства (без изменения маршрута по умолчанию):

```bash
sudo ip tuntap add dev tg-tun mode tun user "$USER"
sudo ip link set dev tg-tun mtu 1500 up
```

В JSON укажите `"mode":"vpn","tunInterface":"tg-tun"`. Панель в этом режиме выключается, управление TUN и маршрутизацией остаётся у администратора. После остановки удалите собственные маршруты и устройство. UDP/QUIC идут напрямую, ICMP и скрытые SNI не обрабатываются. Реальная настройка серверной сети и пропускная способность не проверены.
