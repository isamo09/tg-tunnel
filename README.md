# TG Tunnel

<p align="center"><img src="internal/panel/web/icon.svg" width="100" alt="TG Tunnel"></p>

[![Build TG Tunnel](https://github.com/isamo09/tg-tunnel/actions/workflows/build.yml/badge.svg)](https://github.com/isamo09/tg-tunnel/actions/workflows/build.yml) [![MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

**Локальный MTProto/WSS для Telegram и выборочная обработка TLS-трафика для других сервисов.** Единое Go-ядро, встроенная панель, Windows / Linux / macOS / Android.

[Скачать](https://github.com/isamo09/tg-tunnel/releases) · [История версий](CHANGELOG.md) · [Сервер](docs/SERVER.md) · [Android](android/README.md) · [Технические детали](docs/ARCHITECTURE.md) · [Сборка](docs/BUILD.md)

## Как это работает

![Схема двух режимов](docs/architecture.svg)

| Режим | Подключение | Что делает |
|---|---|---|
| **TG прокси** | MTProto на localhost | Подключает Telegram к его DC через WSS; автоматический выбор маршрута, резервный TCP по желанию. |
| **Общий прокси** | HTTP/HTTPS CONNECT на desktop, системный VpnService на Android | Обрабатывает первую TLS-запись по правилам; остальные соединения передаёт напрямую. |
| **Сервер** | Консоль, локальный прокси или настроенный Linux TUN | Выбор режима в JSON-конфиге, статистика, обновления. |

Это не удалённый VPN, не анонимайзер и не MITM. IP пользователя не меняется. Работа против конкретного DPI не гарантирована. Общий режим Android и Linux TUN экспериментальны; UDP/QUIC идут без модификации, ICMP не поддерживается.

## Быстрый старт

1. Скачайте сборку своей платформы из Releases. При необходимости распакуйте ZIP.
2. Выберите режим. Нажмите круглую кнопку запуска.
3. Для Telegram нажмите «Открыть Telegram» и подтвердите добавление прокси.
4. Для общего режима на Android подтвердите системное разрешение VPN. На Windows/Linux/macOS укажите адрес HTTP/HTTPS-прокси из панели в сетевых настройках; исключите localhost и перед остановкой отключите ручной прокси.
5. В меню ⋮ доступны обновления, Debug и **«Не отключать TG прокси»** (включено по умолчанию).

![Режимы и управление: схематичное изображение, не снимок приложения](docs/modes.svg)

Переключение режима не запускает его автоматически. Если Telegram-прокси ранее был включён, он может продолжать работу в фоне и восстанавливаться при открытии приложения. Ручной стоп в TG-режиме сохраняется. Общий режим запускается отдельно. Правила сервисов редактируются в разделе маршрутизации, на Android — «Приложения и сайты». В штатных списках есть Telegram, Discord, YouTube, WhatsApp, Instagram/Facebook, X, Signal, Wikipedia и GitHub.

## Сборки

| Платформа | Файл |
|---|---|
| Windows x64/ARM64 | tg-tunnel-windows-amd64.exe / tg-tunnel-windows-arm64.exe |
| Linux x64/ARM64 GUI | tg-tunnel-desktop-linux-*.zip |
| macOS Intel/Apple Silicon | tg-tunnel-desktop-darwin-*.zip |
| Android | tg-tunnel-android.apk (совместимое имя tg-tunnel-debug.apk) |
| Linux/Windows server | tg-tunnel-server-linux-* / tg-tunnel-server-windows-*.exe |
| iOS | tg-tunnel-ios-library.zip (XCFramework, не приложение) |

Windows требует Microsoft Edge WebView2 Runtime; Linux GUI — GTK 3 и WebKitGTK 4.1. macOS .app подписан ad-hoc, не нотарифицирован.

## Обновления

Стабильный канал выбирает релизы, предварительный — самую новую версию из релизов и пререлизов. Загрузка показывает фактические байты/проценты, если известен размер файла. SHA256 проверяется до установки. Android требует неизменный пакет, сертификат и больший versionCode, а также подтверждение установщика. На Windows GUI watchdog ограниченно перезапускает процесс при ненулевом коде выхода; штатный выход не перезапускается. При аварийном перезапуске восстанавливается ранее запущенный общий прокси.

## Сервер

Консольная версия при первом запуске создаёт `server.json`. Можно выбрать Telegram, общий прокси, оба сразу или Linux TUN (экспериментально, предварительно настроенный интерфейс). Полное описание конфигурации, запуска и ограничений — в [docs/SERVER.md](docs/SERVER.md).

## Источники и проверка

Независимый экспериментальный порт открытого проекта [Flowseal/tg-ws-proxy](https://github.com/Flowseal/tg-ws-proxy) (MIT). Лицензии зависимостей — в [licenses](licenses/). Сборка и тесты не подтверждают работу на конкретной сети или физическом устройстве. Статус конкретного релиза проверяйте в [Actions](https://github.com/isamo09/tg-tunnel/actions).
