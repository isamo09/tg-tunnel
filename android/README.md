# Android: интеграция через gomobile

Пример приложения Android Studio, не тестировался на телефоне. Проверена
генерация Java-обёртки через gobind (см. TEST-REPORT.md). Предыдущая серия AAR/APK собрана GitHub Actions; статус новой сборки проверяйте в Actions.

## 1. Подготовка

- Go 1.26+ для выбранной версии gomobile (desktop-ядро работает с Go 1.24.11).
- JDK 17+ (AGP 8.9.2), Android SDK Platform 35, NDK (например 27.x),
  Android SDK Build Tools.
- Android Studio / Gradle 8.11.1. Gradle wrapper не включён.
- Установите ANDROID_HOME на папку SDK, ANDROID_NDK_HOME на установленный NDK
  (например, `$ANDROID_HOME/ndk/27.2.12479018`).
- Добавьте Go bin (`go env GOPATH` + /bin) в PATH.

Понадобится сеть для загрузки компонентов. Из корня проекта:

    go install golang.org/x/mobile/cmd/gomobile@v0.0.0-20261210021432-8278c22f72ca
    go install golang.org/x/mobile/cmd/gobind@v0.0.0-20261210021432-8278c22f72ca
    gomobile init
    go get -tool golang.org/x/mobile/cmd/gobind@v0.0.0-20261210021432-8278c22f72ca
    gomobile bind -target=android/arm64,android/arm,android/amd64 -androidapi 26 -o android/app/libs/mobile.aar ./mobile

Последний go get меняет go.mod/go.sum; при желании делайте это в копии
проекта, чтобы оставить настольный go.mod на Go 1.24.11. AAR включает
нативное ядро и Java binding. В этой среде Android SDK/NDK отсутствуют,
поэтому команды AAR/Gradle предоставлены как непроверенная инструкция.

## 2. Сборка приложения

Откройте каталог android/ в Android Studio. Дождитесь Gradle sync,
выберите SDK 35 и JDK 17/21, затем Build APK(s). Или из android/:

    gradle :app:assembleDebug

Ожидаемый путь: app/build/outputs/apk/debug/app-debug.apk.
Установка на собственное подключённое устройство:

    adb install -r app/build/outputs/apk/debug/app-debug.apk

Источник Android-обёртки — app/src/main/java/com/example/tgtunnel.
Debug APK предназначен для испытаний. Установочные ключи разных CI-сборок могут отличаться; для обновления поверх установленного приложения требуется постоянный закрытый ключ подписи.

## 3. Как запустить

1. Открыть TG Tunnel, нажать «Запустить службу» (разрешить уведомления при запросе).
2. Дождаться загрузки встроенной панели. Прокси предпочитает 127.0.0.1:1443 (если занят, выбирает свободный), HTTP
   на случайном свободном порту.
3. «Открыть Telegram» запускает tg://proxy через Android Intent. При необходимости
   скопировать ссылку вручную. Telegram должен быть установлен на том же устройстве.
4. Оставить Foreground Service запущенным; UI можно свернуть.
5. Кнопка в веб-панели останавливает только прокси. Верхняя нативная кнопка
   «Остановить» завершает службу и HTTP-панель.

Root и системный VPN для такого локального сокета не нужны. Android
может выгрузить процесс; пример не включает автозапуск, watchdog,
сервис не перезапускается автоматически. Android 14+ требует указания
типа FGS: пример декларирует specialUse для пользовательского прокси
с уведомлением. Для публикации Google Play требуется обоснование этого типа
и проверка политики; одобрение не гарантируется. OEM-ограничения,
доступ Telegram к локальному сокету и поведение в фоне проверяйте на реальном устройстве.

## 4. Java API, сгенерированный gobind

    import mobile.Mobile;
    String address = Mobile.start(1443L, 0L, "", false);
    String statusJson = Mobile.status();
    String panelUrl = Mobile.panelAddress();
    Mobile.stop();

start возвращает URL панели со случайным токеном; вызывает Exception при ошибке.
Пустой secret означает случайный секрет; передайте 32 hex-символа для постоянного.
Аргументы первого запуска действуют до Stop. Вызывайте Start/Stop вне UI-потока.
WebView должен загружать только возвращённый loopback URL и передавать
tg://proxy в Intent. Не выставляйте HTTP-панель на внешние интерфейсы.
Не нужно добавлять JavaScript bridge.

Документация:
- https://pkg.go.dev/golang.org/x/mobile/cmd/gomobile
- https://developer.android.com/develop/background-work/services/fgs/service-types

## Обновления 0.4

Нативный экран обновлений позволяет выбрать «Релизы» (только стабильные) / «Все версии» (релизы и пререлизы) и включить автоматическую загрузку. Проверка при открытии и каждые 30 минут активного Activity; APK скачивается в закрытый кеш, проверяется SHA-256 по GitHub `SHA256SUMS.txt` и имя пакета, затем передаётся системному установщику по read-only URI. Android требует подтверждение установки, разрешение на установку из этого приложения и совпадение подписи. Без постоянного ключа старые debug APK могут требовать удаления; это удаляет настройки. Для CI настройте secrets из корневого README.


Общий режим: выберите «Общий прокси» перед запуском. HTTP/HTTPS CONNECT на 127.0.0.1 (фактический порт в панели). Настройка Wi-Fi или отдельного приложения ручная. Это не VpnService/TUN, не перехватывает все приложения, UDP/QUIC или сотовую сеть. Дополнительный локальный порт обрабатывает TLS всех приложений, явно использующих этот порт. Поддержка Wi-Fi HTTP-прокси зависит от прошивки.
