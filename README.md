# TG Tunnel

[![Build TG Tunnel](https://github.com/isamo09/tg-tunnel/actions/workflows/build.yml/badge.svg)](https://github.com/isamo09/tg-tunnel/actions/workflows/build.yml)
[![MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

**Локальный MTProto → WSS прокси для Telegram • Go • Windows / Linux / macOS / Android**

[Скачать сборки](https://github.com/isamo09/tg-tunnel/releases) · [GitHub Actions](https://github.com/isamo09/tg-tunnel/actions) · [Android](android/README.md) · [Отчёт о проверках](TEST-REPORT.md)

> Экспериментальная версия 0.2. Подключение к реальному Telegram и эффективность на конкретной сети не подтверждены.

## Загрузки

Готовые сборки появляются в разделе [Releases](https://github.com/isamo09/tg-tunnel/releases) после успешных заданий CI. В [Actions](https://github.com/isamo09/tg-tunnel/actions) также доступны артефакты каждого запуска.

| Платформа | Файл |
|---|---|
| Windows x64 | `tg-tunnel-windows-amd64.zip` |
| Windows ARM64 | `tg-tunnel-windows-arm64.zip` |
| Linux x64 / ARM64 | `tg-tunnel-linux-amd64.zip` / `tg-tunnel-linux-arm64.zip` |
| macOS Intel / Apple Silicon | `tg-tunnel-darwin-amd64.zip` / `tg-tunnel-darwin-arm64.zip` |
| Android APK + AAR | `tg-tunnel-android.zip` |
| iOS (библиотека, не приложение) | `tg-tunnel-ios-library.zip` |

Чтобы запустить Windows-версию, распакуйте ZIP и выполните `.\tg-tunnel.exe` в PowerShell. Никаких Python и Go для запуска готового бинарника не нужно. Панель выделяет свободный локальный порт автоматически; откройте полный URL из консоли.

## О проекте

Минимальный локальный мост MTProto → WSS для Telegram с единственным Go-ядром,
встроенным HTML/CSS/JS и интерфейсом для gomobile. Независимый экспериментальный
порт алгоритмов открытого проекта [Flowseal/tg-ws-proxy](https://github.com/Flowseal/tg-ws-proxy)
(лицензия MIT; см. LICENSE). Это не официальный релиз Flowseal, не VPN и не
клиент Telegram.

**Статус:** исходники, не готовый Android APK. Проверки выполнены на Linux;
соединение с настоящим Telegram и эффективность на конкретной сети не проверены.

## Быстрый старт (Windows)

1. Установите Go 1.24.11 или новее с https://go.dev/dl/.
2. Распакуйте архив, в PowerShell перейдите в корневой каталог проекта.
3. Выполните:

    go mod download
    go build -buildvcs=false -trimpath -ldflags="-s -w" -o tg-tunnel.exe ./cmd/tg-tunnel
    .\tg-tunnel.exe

4. Скопируйте **полный** URL после строки `Open local panel:` в браузер.
   Не просто 127.0.0.1 — случайный путь защищает локальную панель.
5. Нажмите «Открыть Telegram» или скопируйте ссылку в Telegram.
   При ручном вводе выберите MTProto, адрес 127.0.0.1, порт из панели,
   secret из ссылки (включая префикс dd).
6. Оставьте процесс запущенным. Ctrl+C завершает ядро и панель.
   Кнопка питания в панели останавливает только прокси.

Рекомендуется не публиковать секрет и полный URL панели.

## Linux / macOS

    go mod download
    go build -buildvcs=false -trimpath -ldflags="-s -w" -o tg-tunnel ./cmd/tg-tunnel
    ./tg-tunnel

Без отдельного бинарника: `go run -buildvcs=false ./cmd/tg-tunnel`.
Для сборки шести настольных архитектур: `bash scripts/build.sh`.
В Windows: `powershell -File scripts/build.ps1` (скрипт выполняйте только в
разрешённой конфигурации PowerShell). Файлы появятся в dist/.

## Параметры

| Флаг | По умолчанию | Назначение |
|---|---|---|
| -port | 1443 | Предпочтительный TCP-порт MTProto; при конфликте или запрете ОС выбирается свободный |
| -web-port | 0 | Автоматический HTTP-порт управления; указанный вручную порт тоже имеет fallback |
| -secret | случайные 16 байт | 32 hex-символа **без** dd; один на процесс |
| -dc-ip | 2:149.154.167.220,4:149.154.167.220 | исходная DC-карта IP для WSS; далее DNS |
| -tcp-fallback | false | разрешить прямой TCP при ошибке WSS |

Например, при занятом порте:

    ./tg-tunnel -port 2443 -web-port 8081

При проблеме с IP-адресами можно убрать фиксированные маршруты:

    ./tg-tunnel -dc-ip=""

Чтобы Telegram не требовал новой ссылки при каждом новом запуске процесса,
задайте собственный постоянный секрет через -secret. Сгенерируйте криптографически
случайные 16 байт, не используйте публичные примеры. На Linux/macOS:
`openssl rand -hex 16`; на Windows PowerShell 7:
`[Convert]::ToHexString([System.Security.Cryptography.RandomNumberGenerator]::GetBytes(16)).ToLowerInvariant()`.
На Android пример хранит случайный секрет в закрытых SharedPreferences.
Учитывайте, что аргументы запуска могут быть видны локальным процессам.

## Архитектура

    Telegram (MTProto dd, TCP 127.0.0.1:1443)
       |
       v
    Go: obfuscated2 init → DC / media / test + AES-CTR
       |                              ^
       v                              |
    Новый init + транспортное перекодирование
       |
       v
    WSS wss://kws{dc}.web.telegram.org/apiws (binary)
       |
       v
    Telegram DC

    Браузер / Android WebView
       |
    HTTP 127.0.0.1:<web-port>/<случайный токен>/
       |
    Go core Start / Stop / Status

### Что перенесено из оригинала

- Анализ 64-байтной MTProto obfuscated2-инициализации, SHA-256 + AES-256-CTR
  с секретом, определение DC, media (отрицательный индекс) и test DC.
- Независимая инициализация obfuscated2 для upstream без proxy secret,
  двустороннее преобразование транспортного шифрования.
  Содержимое MTProto-сообщений не расшифровывается на уровне auth key.
- Протоколы abridged, intermediate, padded intermediate; пакетные границы
  на направлении клиент → WSS (с учётом длины и quick-ack bit).
- WSS с binary subprotocol, TLS 1.2+, проверкой сертификатов, IP pinning
  для DC2/DC4 с DNS fallback, отдельными media-доменами.
- При явном -tcp-fallback: если WSS не подключён, попытка прямого TCP
  к известному DC на 443. После отправки init смены транспорта нет.
- Нет стороннего прокси-сервера, телеметрии, CDN в интерфейсе или VPN.
- Счётчики активных/общих соединений, выбранных транспортов, байтов,
  ошибок с последним сообщением; они сбрасываются только при завершении ядра.
  WSS/TCP означает успешную отправку init, а не авторизацию в Telegram.

### Осознанные упрощения

Не перенесены Fake TLS (ee-секреты), Cloudflare Worker/CFProxy, H2 для медиа,
domain fronting, пул соединений, DNS-ротация списков, PROXY protocol, tray,
автообновление и конфигурационный файл. WSS создаётся по требованию.
Маршруты DC и IP статичны и могут меняться. При отказе/302 никаких редиректов
на произвольные серверы; доступны только заданные домены и разрешённый TCP.
DC 1–5, 203 и test 10001–10003 распознаются, но их доступность не проверялась.
Видеозвонки, UDP, CDN и загрузка больших медиа отдельно не тестировались.
iOS требует отдельного анализа фонового выполнения и совместимости.

### Безопасность

Оба сервера принимают только 127.0.0.1 (IPv4); не меняйте адрес на публичный.
Веб-панель имеет случайный 192-битный путь, проверяет Host, Origin,
Sec-Fetch-Site, методы и специальный HTTP-заголовок для изменения состояния.
Пароль/путь не передавайте другим приложениям. Локальный хост не изолирует
привилегированные программы на устройстве; TLS-verification upstream не отключена.
Соединения ограничены 64 клиентами; заголовок 10 с, размер пакета 16 МиБ,
запись 30 с. Это не аудит безопасности и не production-сервис.

## Android

См. [android/README.md](android/README.md). В архиве готовый Go API для gomobile
и пример приложения с Foreground Service + WebView, без root/VpnService.
Для AAR и APK требуются SDK/NDK/JDK/Gradle. AAR и APK в архив не включены.
Быстрый альтернативный эксперимент — Termux с установленным Go:
запустить CLI как в Linux и открыть URL в браузере телефона; работа фонового
процесса и поддержка Go в конкретной версии Termux не проверены.

## Проверки

`go test -race ./...` (на платформе с поддержкой race detector), `go vet ./...`.
Обычный `go test ./...` подходит для Windows без C toolchain.

См. TEST-REPORT.md — точные результаты и непроверенные аспекты.

## Структура

    cmd/tg-tunnel/         CLI и параметры
    internal/core/        MTProto init, AES, пакетирование, WSS/TCP
    internal/panel/       HTTP API + встроенные статические файлы
    mobile/               Start, Stop, PanelAddress, Status
    android/              пример приложения + инструкции
    scripts/              сборка настольных платформ

## Источники и лицензии

- https://github.com/Flowseal/tg-ws-proxy — README и MIT LICENSE.
- https://github.com/Flowseal/tg-ws-proxy/blob/main/proxy/tg_ws_proxy.py
  — handshake, relay init, crypto context, обработка клиента.
- https://github.com/Flowseal/tg-ws-proxy/blob/main/proxy/bridge.py
  — packet splitting, двустороннее преобразование.
- https://github.com/Flowseal/tg-ws-proxy/blob/main/proxy/utils.py
  — DC IP-адреса, WSS hosts/path, media и test DC.
- https://github.com/Flowseal/tg-ws-proxy/blob/main/proxy/pool.py
  — подключение к DC, IP overrides.
- https://github.com/Flowseal/tg-ws-proxy/blob/main/proxy/raw_websocket.py
  — WSS upgrade и binary frames.
- https://github.com/gorilla/websocket — библиотека WebSocket
  стороннего проекта, BSD-2-Clause, v1.5.3 (go.mod, go.sum).

Исходные Python-файлы не включены. MIT notice оригинала сохранён в LICENSE.

## Версия 0.2 — исправление портов

Панель по умолчанию использует динамический порт, выделенный ОС при bind.
Если выбранный MTProto-порт или заданный вручную HTTP-порт занят или
зарезервирован Windows, ядро сразу пробует bind на 127.0.0.1:0.
Два экземпляра работают на разных портах; первый не завершается и не изменяется.
Проверка занятости выполняется самим bind без гонки между проверкой и запуском.
Выбранный порт прокси сохраняется при Stop/Start в пределах процесса,
если он остаётся доступен. Используйте адрес и ссылку из текущей панели.

## GitHub Actions

Workflow .github/workflows/build.yml запускается при push в main/master,
pull request или вручную через Actions → Build TG Tunnel → Run workflow.
Артефакты: Windows, Linux и macOS (x64/ARM64), Android debug APK и AAR
(arm64, arm, x86, x86_64), iOS XCFramework (только библиотека, не IPA).
Каждый push в main публикует предварительный релиз с номером сборки, если desktop-сборки успешны. Успешные мобильные артефакты добавляются в тот же релиз; отсутствующие платформы указаны в описании. Тег v* также запускает публикацию релиза. Android/iOS сборки требуют облачных
runner и пока не проверены локально. Никаких секретов разработчика для APK
debug не требуется; приложение iOS пока не реализовано.

## Обратная связь

Если возникла ошибка, создайте [Issue](https://github.com/isamo09/tg-tunnel/issues/new/choose).
Укажите версию программы, ОС, архитектуру и текст ошибки. Не публикуйте
секрет MTProto, полный адрес веб-панели или другие личные данные.
