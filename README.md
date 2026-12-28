# TG Tunnel

![TG Tunnel](internal/panel/web/icon.svg)

[![Build TG Tunnel](https://github.com/isamo09/tg-tunnel/actions/workflows/build.yml/badge.svg)](https://github.com/isamo09/tg-tunnel/actions/workflows/build.yml)
[![MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

**Локальный MTProto → WSS прокси для Telegram • Go • Windows / Linux / macOS / Android**

[Скачать сборки](https://github.com/isamo09/tg-tunnel/releases) · [GitHub Actions](https://github.com/isamo09/tg-tunnel/actions) · [Android](android/README.md) · [Отчёт о проверках](TEST-REPORT.md)

## Патч 0.6.1 (prerelease)

- Desktop: сохранение размеров окна, независимые колонки, меню «⋮» в WebView; диагностика и статистика маршрута видны только в Debug. Выбор маршрута и обновления открываются в HTML-диалогах.
- Маршрут: предпочтение пользователя на новых сессиях, запасной вариант при отказе. Рабочие сессии не разрываются для перепроверки; период исследования увеличен до пяти минут на DC. Не больше двух параллельных рукопожатий, проигравшее закрывается до передачи MTProto. Если отправка служебного заголовка не удалась, возможна одна безопасная повторная попытка с новыми ключами. Таймер ожидания первого ответа удалён; таймаут чтения WSS включается только после фактического pong. Локальные завершения и обрывы после обмена данными показаны отдельно от ошибок подключения. Реальные сетевые обрывы полностью исключить нельзя.
- Android: можно явно проверить совместимость старшего/старого APK при смене канала; система требует ту же подпись, пакет и строго больший versionCode. Без прежнего ключа или с меньшим versionCode откат поверх существующей установки блокируется, даже если версия называется стабильной. CI публикует отдельное сравнение с последним стабильным и предварительным релизами.
- Apple: исправлен порядок аргументов lipo для проверки Mach-O. CI также проверяет подпись .app. iOS остаётся XCFramework.

## Пререлиз 0.6.0

- Android: постоянное уведомление службы с контекстной кнопкой **Старт/Стоп** и отдельным **Выход**. Стоп сохраняет панель и настройки, Выход завершает службу; действия зависят от разрешения уведомлений и системной оболочки.
- Автовыбор маршрута на всех платформах: отдельная история по DC/медиа/тесту, оценка скорости реального потока и задержки первого ответа, cooldown после ошибок, периодическая перепроверка на новых подключениях. При первом запросе без ответа 20 секунд соединение закрывается для переподключения клиентом. Действующие успешные сеансы не переносятся между маршрутами.
- Нативные варианты: WSS по системному DNS, IPv4/IPv6, закреплённый IP при наличии DC-override, TLS 1.2/1.3, разделение TCP-записи ClientHello, разделение исходной TLS handshake-записи на корректные записи, комбинации с закреплённым IP, официальный альтернативный media-домен. Прямой MTProto TCP допускается только при явном включении в панели или CLI. Смена SNI/отключение TLS-проверок не применяются. Это не VPN, не гарантия обхода конкретного DPI; DNS-over-HTTPS, ECH, сторонние туннели и низкоуровневые методы с raw-пакетами не входят в этот локальный прокси.
- В панели: маршрут, последний измеренный темп передачи, задержка, переключения и сброс истории. Измерение зависит от реальной нагрузки, а не от искусственных запросов к сервисам скорости.
- Apple CI: единый runner для Intel/ARM64 macOS и iOS XCFramework, архитектуры проверяются на Mac; в ручном запуске можно выбрать Intel, ARM или собственный macOS runner. Apple-артефакты публикуются независимо от Windows/Linux/Android. Подпись macOS ad-hoc (не Developer ID, не нотарифицирована).
- Android: постоянный закрытый ключ в Actions Secrets по-прежнему обязателен для обновления поверх установленных APK. Старый debug-ключ из APK извлечь нельзя. Системное подтверждение установки остаётся обязательным.

## Версия 0.5.0

- **Windows x64/ARM64** — встроенная панель WebView2, без внешнего браузера и консоли. Закрытие окна сворачивает в трей.
- **Linux x64/ARM64** — нативное окно GTK/WebKit, без браузера. Требуются GTK 3 и WebKitGTK 4.1 (Ubuntu 24.04/Debian: `sudo apt install libgtk-3-0 libwebkit2gtk-4.1-0`; название GTK-пакета зависит от дистрибутива).
- **macOS Intel/Apple Silicon** — нативное окно WKWebView, ZIP содержит .app; подпись/нотаризация Apple не настроены.
- **Android** — единая панель с отключённым выделением и подсветкой касания, сворачиваемая диагностика, виброотклик при касании и отпускании (если разрешено системными настройками).
- **Сервер** — отдельные консольные бинарники, необязательная локальная панель.
- Все приложения и CLI проверяют GitHub Releases. Канал по умолчанию определяется установленной версией; доступен выбор stable/prerelease. Автоустановка на desktop и сервере по желанию; Android требует подтверждения системного установщика.

| Платформа | Файл |
|---|---|
| Windows x64/ARM64 | `tg-tunnel-windows-amd64.exe` / `tg-tunnel-windows-arm64.exe` |
| Linux x64/ARM64 | `tg-tunnel-desktop-linux-amd64` / `tg-tunnel-desktop-linux-arm64` (или ZIP с ярлыком) |
| macOS Intel/Apple Silicon | `tg-tunnel-desktop-darwin-amd64.zip` / `tg-tunnel-desktop-darwin-arm64.zip` (.app) |
| Linux/Windows server | `tg-tunnel-server-linux-*` / `tg-tunnel-server-windows-*.exe` |
| macOS CLI | `tg-tunnel-darwin-*` |
| Android | `tg-tunnel-debug.apk` / `tg-tunnel-mobile.aar` |
| iOS | `tg-tunnel-ios-library.zip` (библиотека, не приложение) |

Скачать: [Releases](https://github.com/isamo09/tg-tunnel/releases). SHA256SUMS.txt — контрольные суммы.
Для Linux/macOS отдельному бинарнику может потребоваться `chmod +x имя`. Windows требует установленный Microsoft Edge WebView2 Runtime, приложение предложит официальный установщик при отсутствии.

### Обновление Android поверх установленного приложения

Требуется тот же applicationId, тот же сертификат и более высокий versionCode. Приложение проверяет эти условия **до запуска установщика**. CI сравнивает сертификат с предыдущей публикацией и прикладывает `tg-tunnel-android-verification.txt`.

Для постоянной подписи владелец репозитория один раз запускает на своём компьютере `powershell -File scripts/setup-android-signing.ps1` (JDK, GitHub CLI, авторизация владельца). Скрипт создаёт ключ в личном каталоге и отправляет его только как GitHub Actions secrets. Ключ и пароль необходимо сохранить в приватной резервной копии. Старые APK с временной debug-подписью могут потребовать одну переустановку; без исходного ключа обновление поверх невозможно. Без секретов CI продолжит использовать временную debug-подпись.

### Сервер и каналы

```bash
./tg-tunnel-server-linux-amd64 -no-panel -auto-update -update-channel stable
```

CLI: `-version`, `-check-update`, `-update`, `-auto-update` (opt-in), `-update-channel stable|prerelease`, `-no-panel`. Для установки нужны права записи в каталог бинарника. Обновление сверяет SHA256 и сохраняет предыдущую копию. Под supervisor лучше обновлять вручную по расписанию. Push в main создаёт prerelease, версия без суффикса публикуется через тег или ручной запуск CI с указанием версии. Apple-артефакты прикрепляются отдельными работами.

> Экспериментальный проект. Сборка не подтверждает подключение к реальному Telegram, работу на физическом устройстве или установку обновления на каждой ОС.

## О проекте

Минимальный локальный мост MTProto → WSS для Telegram с единственным Go-ядром,
встроенным HTML/CSS/JS и интерфейсом для gomobile. Независимый экспериментальный
порт алгоритмов открытого проекта [Flowseal/tg-ws-proxy](https://github.com/Flowseal/tg-ws-proxy)
(лицензия MIT; см. LICENSE). Это не официальный релиз Flowseal, не VPN и не
клиент Telegram.

**Статус:** экспериментальные сборки, подробности конкретного запуска в GitHub Actions;
соединение с настоящим Telegram и эффективность на конкретной сети не проверены.

## Быстрый старт (Windows CLI из исходников)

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

## Linux / macOS (CLI)

    go mod download
    go build -buildvcs=false -trimpath -ldflags="-s -w" -o tg-tunnel ./cmd/tg-tunnel
    ./tg-tunnel

Без отдельного бинарника: `go run -buildvcs=false ./cmd/tg-tunnel`.
Для сборки консольных архитектур: `bash scripts/build.sh`.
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

### Нативная GUI-сборка из исходников

Windows: `go build -ldflags="-H windowsgui" -o tg-tunnel.exe ./cmd/tg-tray`. Linux: установите dev-пакеты GTK3 и WebKitGTK, затем `PKG_CONFIG="$PWD/scripts/pkg-config-webkit" CGO_ENABLED=1 go build -tags desktop -o tg-tunnel ./cmd/tg-tray`. macOS: Xcode Command Line Tools и `CGO_ENABLED=1 go build -tags desktop -o tg-tunnel ./cmd/tg-tray`.
