# Сборка

Go 1.24.11 или новее. Из корня репозитория:

```bash
go mod download
go test ./...
go build -trimpath -o tg-tunnel ./cmd/tg-tunnel
```

Windows: `go build -ldflags="-H windowsgui" -o tg-tunnel.exe ./cmd/tg-tray`; нужен WebView2. Linux/macOS GUI: `go build -tags desktop ./cmd/tg-tray` с нативными зависимостями (GTK/WebKitGTK на Linux, Xcode на macOS). Android: [android/README.md](../android/README.md). iOS — gomobile XCFramework. CI собирает архитектуры отдельно, проверяет APK и SHA256, публикует пререлиз при push в main. Стабильная версия создаётся тегом без суффикса.

Подпись Android: владелец один раз запускает `scripts/setup-android-signing.ps1` после gh auth login. Приватный ключ хранить вне репозитория; для обновления поверх APK обязательны прежний сертификат и более высокий versionCode. macOS ad-hoc подпись не заменяет Developer ID и нотарификацию.
