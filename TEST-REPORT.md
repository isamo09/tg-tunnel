# 0.6.0 — локальные проверки

- Go unit tests, race detector, vet: см. CI и историю запуска. Новые тесты покрывают выбор при разных скоростях, отказ и повторное исследование, изоляцию DC, opt-in TCP, сохранение TLS handshake-байтов и подключение к локальному TLS/WebSocket серверу с разделённой TLS-записью.
- Реальные DPI, скорость в сетях пользователей, установка APK поверх старого, уведомления Android на телефоне, macOS GUI и iOS на устройстве не проверены локально. Apple runner может не получить ресурс из-за очереди GitHub; отдельный CI-статус обязателен.

# Отчёт о проверках MVP

Среда: Linux amd64, Go 1.24.11, дата 28.12.2026 (по часовому поясу пользователя).
Сетевые тесты используют локальные mock endpoints, не настоящие DC.

| Проверка | Результат |
|---|---|
| go test -race -count=1 ./... | PASS: core, panel, mobile |
| go test -count=10 ./internal/core | PASS |
| go vet ./... | PASS |
| go mod verify | PASS |
| node --check internal/panel/web/app.js | PASS |
| bash -n scripts/build.sh | PASS |
| scripts/build.sh, CGO_ENABLED=0 | PASS: linux/amd64, linux/arm64, windows/amd64, windows/arm64, darwin/amd64, darwin/arm64 |
| Запуск собранного linux/amd64 CLI | PASS: локальный HTTP, страницы/JS/CSS, JSON API start/stop, ссылка tg://proxy, корректное SIGINT завершение |
| gobind -lang=java для mobile, версия v0.0.0-20261210021432-8278c22f72ca | PASS: сгенерированы Java/C/Go binding sources; Java API соответствует Android-примеру |
| Визуальный тест Chromium | НЕ выполнен: Chromium отсутствовал, скачивание headless shell отклонено (HTTP 403). Статические файлы и HTTP API проверены. |
| AAR, Android Gradle APK, установка на телефон | НЕ выполнены: Android SDK/NDK отсутствуют |
| Реальное подключение официального Telegram | НЕ выполнено |
| Запуск Windows/macOS/ARM-артефактов | НЕ выполнен (только кросс-компиляция) |
| Реальная доступность Telegram DC, обход ограничений, медиа, скорость | НЕ проверялись |

## Что проверяет тестовый набор

- TestKnownInit: фиксированный входной вектор, независимо подготовленный
  OpenSSL AES-256-CTR и Python SHA-256.
- TestHandshake: DC/media/test, 3 transport tags, rejection неверного секрета,
  позиция CTR после 64-байтного заголовка.
- TestPacketBoundaries: границы двух пакетов, короткий/длинный abridged,
  quick-ack bit, отказ oversized.
- TestWSSBridge: сквозной клиент TCP → ядро → локальный WSS-сервер с доверенным
  тестовым TLS-сертификатом; раздельные binary messages и двусторонняя полезная
  нагрузка в разных CTR-ключах, фрагментированный клиентский ввод.
- TestTLSVerification: локальному WSS-серверу с недоверенным сертификатом отказано.
- TestTCPBridge: передача через локальный TCP-мок (путь преобразования TCP);
  автоматический выбор реального удалённого TCP fallback не проверялся.
- TestStopRestart: закрытие/повторный запуск локального слушателя.
- TestPanel: выдача HTML, HTTP start/stop/status, запрет GET на изменяющем
  endpoint, постороннего Origin и POST без обязательного заголовка.
- TestLifecycle: Start/Stop Go mobile API на Linux.

Тесты демонстрируют корректность ограниченных сценариев, но не полноценную
MTProto/Telegram совместимость; отсутствует production-аудит и сетевой
бенчмарк. Не обещается работоспособность на конкретной сети или устройстве.

## Сгенерированный Java API

    package mobile;
    public static native String panelAddress();
    public static native String start(long port, long webPort, String secret, boolean tcpFallback) throws Exception;
    public static native String status();
    public static native void stop();

AAR не собран. Сценарий сборки в android/README.md требует SDK/NDK.

## Повторить

    go mod download
    go test -race -count=1 ./...
    go vet ./...
    bash scripts/build.sh

## Дополнительные проверки версии 0.2 (автоматические порты)

- PASS: `go test -race -count=1 ./...` — core, loopback, panel, mobile.
- PASS: `go vet ./...`.
- PASS: два прокси с одинаковым предпочтительным портом: второй получает
  свободный, первый продолжает работать; Stop/Start второго сохраняет порт.
- PASS: два HTTP-сервера с одинаковым предпочтительным портом, оба доступны.
- PASS: сквозной smoke-test двух отдельных CLI-процессов с занятыми обоими
  предпочтительными портами; оба запустились, получили разные порты, API работает.
- PASS: повторная сборка всех 6 desktop-таргетов.
- PASS: actionlint v1.7.7 — проверка синтаксиса GitHub Actions.
- НЕ ПРОВЕРЕНО: WSAEACCES непосредственно на Windows (исправление использует
  общий fallback на любой сбой bind); GitHub Actions ещё не запускались;
  Android/iOS артефакты и настоящий Telegram не проверены.

## Серия 0.3 — локальная проверка

На Linux Go 1.24.11: `go test -race -count=20 ./...`, `go vet ./...` и actionlint для workflow прошли. Проверены локальный WSS обмен и отдельный учёт close 1006 после обмена, API версии и защита update endpoint, выбор свежего prerelease по числовому номеру сборки на тестовом HTTP-сервере. SVG превью и PNG проверены; Windows ARM64 COFF-ресурс собран и слинкован в EXE. Живой Telegram, запуск новой Android/macOS сборки и проверка обновлений с телефона не проверялись. Предыдущий GitHub run 52250181904: Linux/Windows тесты, Android AAR/APK и iOS XCFramework прошли, macOS-тест был отменён, desktop/release пропущены.

## Серия 0.4 — локальные проверки

Go 1.24.11: тесты, race detector, go vet, Windows GUI кросс-компиляция x64/ARM64 (PE GUI subsystem), проверка JS и actionlint. Тесты updater: разделение каналов, сравнение номеров, отклонение испорченного SHA256, замена Unix-файла с сохранением резервной копии. Реальный Windows tray и перезапуск после обновления, запуск новой Android сборки и системная установка APK требуют проверки на устройствах. CI собирает, но не гарантирует работу живого Telegram.
