# lanNet

Ранее TG Tunnel. Старые установки обновляются без удаления при совпадении сертификата и идентификатора пакета. В релизах сохраняются старые совместимые имена файлов и новые имена lanNet.

<p align="center"><img src="internal/panel/web/icon.svg" width="100" alt="lanNet"></p>

[![Build lanNet](https://github.com/isamo09/tg-tunnel/actions/workflows/build.yml/badge.svg)](https://github.com/isamo09/tg-tunnel/actions/workflows/build.yml) [![MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

**Локальный MTProto/WSS для Telegram и выборочная обработка TLS-трафика для других сервисов.** Единое Go-ядро, встроенная панель, Windows / Linux / macOS / Android.

[Скачать](https://github.com/isamo09/tg-tunnel/releases) · [История версий](CHANGELOG.md) · [Сервер](docs/SERVER.md) · [Android](android/README.md) · [Технические детали](docs/ARCHITECTURE.md) · [Сборка](docs/BUILD.md)

## Как это работает

![Схема двух режимов](docs/architecture.svg)

| Режим | Подключение | Что делает |
|---|---|---|
| **TG прокси** | MTProto на localhost | Подключает Telegram к его DC через WSS; автоматический выбор маршрута, резервный TCP по желанию. |
| **Локальный VPN / общий прокси** | Android VpnService, системный TUN на Windows/Linux/macOS или HTTP/HTTPS CONNECT | Обрабатывает первую TLS-запись по правилам; остальные соединения передаёт напрямую. |
| **Сервер** | Консоль, локальный прокси или локальный TUN | Выбор режима в JSON-конфиге, статистика, обновления. |

Это не удалённый VPN, не анонимайзер и не MITM. IP пользователя не меняется. Работа против конкретного DPI не гарантирована. Режим системного TUN на всех платформах экспериментален; UDP/QUIC идут без модификации, ICMP не поддерживается.

## Быстрый старт

1. Скачайте сборку своей платформы из Releases. При необходимости распакуйте ZIP.
2. Выберите режим. Нажмите круглую кнопку запуска.
3. Для Telegram нажмите «Открыть Telegram» и подтвердите добавление прокси.
4. Для общего режима на Android подтвердите системное разрешение VPN. На Windows/Linux/macOS в общем режиме можно включить системный TUN (нужны права администратора, на Windows — Wintun); см. [инструкцию](docs/DESKTOP-VPN.md). По умолчанию включён локальный TUN; HTTP/HTTPS-прокси доступен как резерв. Релизный Windows EXE включает Wintun.
5. В меню ⋮ доступны обновления, Debug и **«Не отключать TG прокси»** (включено по умолчанию).

![Режимы и управление: схематичное изображение, не снимок приложения](docs/modes.svg)

Переключение режима не запускает его автоматически. Если Telegram-прокси ранее был включён, он может продолжать работу в фоне и восстанавливаться при открытии приложения. Ручной стоп в TG-режиме сохраняется. Общий режим запускается отдельно. Правила сервисов редактируются в разделе маршрутизации, на Android — «Приложения и сайты». В штатных списках есть Telegram, Discord, YouTube, WhatsApp, Instagram/Facebook, X, Signal, Wikipedia и GitHub.

## Сборки

| Платформа | Файл |
|---|---|
| Windows x64/ARM64 | **lanNet-setup-windows-universal.exe** или отдельные переносимые EXE |
| Linux x64/ARM64 GUI | **lanNet-setup-linux-universal.run** или отдельные ZIP |
| macOS Intel/Apple Silicon | **lanNet-setup-macos-universal.pkg** или DMG / lanNet-desktop-macos-universal.zip |
| Android | lanNet-android.apk |
| Linux/Windows server | lanNet-server-linux-* / lanNet-server-windows-*.exe |
| iOS | lanNet-ios-library.zip (XCFramework, не приложение) |

Windows требует Microsoft Edge WebView2 Runtime; Linux GUI — GTK 3 и WebKitGTK 4.1. macOS .app подписан ad-hoc, не нотарифицирован. v1.0.4 — последняя версия с совместимыми именами tg-tunnel-*; далее только lanNet-*, macos вместо darwin.

Установка и удаление, выбор папки, запрос прав, зависимости: [docs/INSTALL.md](docs/INSTALL.md).

## Обновления

Стабильный канал выбирает релизы, предварительный — самую новую версию из релизов и пререлизов. Загрузка показывает фактические байты/проценты, если известен размер файла. SHA256 проверяется до установки. Android требует неизменный пакет, сертификат и больший versionCode, а также подтверждение установщика. На Windows GUI watchdog ограниченно перезапускает процесс при ненулевом коде выхода; штатный выход не перезапускается. При аварийном перезапуске восстанавливается ранее запущенный общий прокси.

## Сервер

Консольная версия при первом запуске создаёт `server.json`. Можно выбрать Telegram, общий прокси, оба сразу или системный TUN (экспериментально). Полное описание конфигурации, запуска и ограничений — в [docs/SERVER.md](docs/SERVER.md).

## Источники и проверка

Независимый экспериментальный порт открытого проекта [Flowseal/tg-ws-proxy](https://github.com/Flowseal/tg-ws-proxy) (MIT). Лицензии зависимостей — в [licenses](licenses/). Сборка и тесты не подтверждают работу на конкретной сети или физическом устройстве. Статус конкретного релиза проверяйте в [Actions](https://github.com/isamo09/tg-tunnel/actions).

### Установка и удаление (v1.0.5+)

- Windows: `lanNet-setup-windows-universal.exe`, дополнительные настройки каталога и ярлыков в мастере; кнопка удаления активна при обнаружении предыдущей установки.
- Linux: `lanNet-setup-linux-universal.run`, GTK3-мастер с установкой, обновлением и удалением. В дополнительных настройках можно выбрать каталог, ярлык и разрешение локального VPN. Само приложение не запускается от root. Если GTK недоступен, используются системные диалоги или терминал.
- Linux без GUI: `bash lanNet-setup-linux-universal.run --yes --prefix "$HOME/.local/share/lanNet"`; для обновления на месте достаточно `--yes`, для удаления — `--yes --uninstall`. Каталог можно поменять после удаления старой установки, настройки останутся.
- macOS: системный универсальный PKG (Intel/Apple Silicon), приложение удаляется из Applications.
