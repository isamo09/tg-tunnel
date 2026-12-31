#!/usr/bin/env bash
# Self-extracting per-user installer; optional fixed TUN authorization.
set -euo pipefail
prefix="${XDG_DATA_HOME:-$HOME/.local/share}/lanNet"
data="${XDG_DATA_HOME:-$HOME/.local/share}"
yes=0
advanced=0
grant=ask
remove=0
shortcut=0
explicit_prefix=0
while (($#)); do
  case "$1" in
    --yes) yes=1;;
    --uninstall) remove=1;;
    --desktop-shortcut) shortcut=1;;
    --advanced) advanced=1;;
    --grant-vpn) grant=yes;;
    --no-grant-vpn) grant=no;;
    --prefix) shift; prefix="${1:?missing installation folder}"; advanced=1; explicit_prefix=1;;
    --help) printf 'lanNet installer: --yes --uninstall --desktop-shortcut --advanced --prefix /absolute/path [--grant-vpn|--no-grant-vpn]\n'; exit 0;;
    *) echo "Unknown option: $1" >&2; exit 2;;
  esac
  shift
done
if (( EUID == 0 )); then echo 'Run the installer as your regular user, without sudo.' >&2; exit 1; fi
case "$(uname -m)" in x86_64) arch=amd64;; aarch64|arm64) arch=arm64;; *) echo 'Unsupported architecture' >&2; exit 1;; esac
# Detect managed installations, including the previous desktop-entry format.
valid_path() { [[ "$1" == /* && "$1" != / && "$1" != *[$'\n\r\t"\\$\x60%']* ]]; }
valid_path "$data" || { echo 'Invalid data folder' >&2; exit 1; }
registry="$data/lanNet-install-location"
installed=
if [[ -f "$registry" && ! -L "$registry" ]]; then
  IFS= read -r installed < "$registry" || true
elif [[ -f "$data/applications/lannet.desktop" ]]; then
  installed=$(sed -n 's|^Exec="\(.*\)/lanNet"$|\1|p' "$data/applications/lannet.desktop" | head -n 1)
fi
if ! valid_path "$installed" || [[ ! -x "$installed/lanNet" || ! -x "$installed/uninstall.sh" || -L "$installed/uninstall.sh" ]]; then installed=; fi
if [[ -n "$installed" && "$explicit_prefix" == 0 ]]; then prefix="$installed"; fi
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
line=$(awk '/^__LANNET_ARCHIVE__$/ {print NR+1; exit}' "$0")
tail -n +"$line" "$0" | tar -xz -C "$tmp"
gui=none
if [[ -n "${DISPLAY:-}${WAYLAND_DISPLAY:-}" ]]; then
  if command -v zenity >/dev/null; then gui=zenity
  elif command -v kdialog >/dev/null; then gui=kdialog
  fi
  if ((!yes && !remove)) && [[ -x "$tmp/ui-$arch" ]]; then
    if selection=$("$tmp/ui-$arch" "$prefix" "$installed" "$tmp/icon.png"); then
      gui=gtk
      mapfile -t selection_lines <<< "$selection"
      case "${selection_lines[0]:-cancel}" in
        install) prefix="${selection_lines[1]}"; [[ "${selection_lines[2]:-0}" == 1 ]] && grant=yes || grant=no; shortcut="${selection_lines[3]:-0}";;
        remove) remove=1;;
        *) exit 0;;
      esac
    fi
  fi
fi
if ((remove)); then
  [[ -n "$installed" ]] || { echo 'lanNet installation not found' >&2; exit 1; }
  if ((yes)) || [[ "$gui" == gtk ]]; then "$installed/uninstall.sh" --yes; else "$installed/uninstall.sh"; fi
  if [[ "$gui" == gtk ]]; then "$tmp/ui-$arch" --message 'lanNet удалён. Настройки сохранены.' || true; fi
  exit 0
fi
if ((!yes)); then
  case "$gui" in
    gtk) :;;
    zenity)
      if ((!advanced)); then
        choice=$(zenity --list --radiolist --title='lanNet — установка' --text="Выберите каталог установки.
По умолчанию: $prefix" --column='' --column='Вариант' --column='Каталог' --hide-column=2 --print-column=2 --width=580 --height=280 TRUE default "$prefix" FALSE custom 'Выбрать другой каталог…') || exit 0
        [[ "$choice" != custom ]] || advanced=1
      fi
      if ((advanced)); then
        prefix=$(zenity --file-selection --directory --title='Каталог установки lanNet' --filename="$prefix/") || exit 0
      fi
      if [[ "$grant" == ask ]]; then
        if zenity --question --title='Права локального VPN' --text="Разрешить текущему пользователю запускать локальный VPN без повторного ввода пароля?

Будет установлен отдельный системный помощник. Само приложение останется обычным пользователем." --ok-label='Разрешить' --cancel-label='Не сейчас'; then grant=yes; else grant=no; fi
      fi
      zenity --question --title=lanNet --text="Установить lanNet в:
$prefix" --ok-label='Установить' --cancel-label='Отмена' || exit 0
      ;;
    kdialog)
      choice=$(kdialog --title 'lanNet — установка' --menu "Каталог установки: $prefix" default 'Стандартная установка' custom 'Выбрать другой каталог') || exit 0
      [[ "$choice" != custom ]] || advanced=1
      if ((advanced)); then prefix=$(kdialog --getexistingdirectory "$HOME" --title 'Каталог установки lanNet') || exit 0; fi
      if [[ "$grant" == ask ]]; then
        if kdialog --yesno 'Разрешить текущему пользователю запускать локальный VPN без повторного ввода пароля?'; then grant=yes; else grant=no; fi
      fi
      kdialog --yesno "Установить lanNet в $prefix?" || exit 0
      ;;
    *)
      printf 'Install lanNet in %s? [Y/n/a=advanced] ' "$prefix"
      read -r answer
      case "$answer" in n|N) exit 0;; a|A) printf 'Absolute installation folder: '; read -r prefix;; esac
      if [[ "$grant" == ask ]]; then
        read -r -p 'Authorize the fixed VPN helper once via Polkit? [y/N] ' answer
        if [[ "$answer" == [yY] ]]; then grant=yes; else grant=no; fi
      fi
      ;;
  esac
fi
valid_path "$prefix" || { echo 'Invalid installation folder' >&2; exit 1; }
if [[ -n "$installed" && "$prefix" != "$installed" ]]; then
  echo 'Uninstall the existing version before changing its installation directory.' >&2; exit 1
fi
test -f "$tmp/$arch"
test -f "$tmp/icon.png"
test -f "$tmp/tun-admin.sh"
test -f "$tmp/tun-helper.sh"
apps="$data/applications"
icon="$data/icons/hicolor/256x256/apps/lannet.png"
# refuse to overwrite unrelated files or follow links at installation targets.
mkdir -p -- "$prefix" "$apps" "$(dirname "$icon")"
for path in "$registry" "$prefix/lanNet" "$prefix/uninstall.sh" "$prefix/tun-admin.sh" "$prefix/.vpn-authorized" "$icon" "$apps/lannet.desktop" "$apps/lannet-uninstall.desktop"; do
  [[ ! -L "$path" ]] || { echo "Refusing symbolic link: $path" >&2; exit 1; }
done
install -m 755 "$tmp/$arch" "$prefix/lanNet"
install -m 644 "$tmp/icon.png" "$icon"
install -m 755 "$tmp/tun-admin.sh" "$prefix/tun-admin.sh"
vpn_note=
if [[ "$grant" == yes && -f "$prefix/.vpn-authorized" && -x /usr/libexec/lannet/tun-helper ]] && cmp -s "$tmp/tun-helper.sh" /usr/libexec/lannet/tun-helper; then
  vpn_note='Права локального VPN уже настроены.'
elif [[ "$grant" == yes ]]; then
  if command -v pkexec >/dev/null && pkexec /bin/sh "$tmp/tun-admin.sh" install "$tmp/tun-helper.sh"; then
    touch "$prefix/.vpn-authorized"
    vpn_note='Права локального VPN настроены.'
  else
    vpn_note='Права VPN не настроены. При запуске будет запрошен пароль.'
    printf '%s\n' "$vpn_note" >&2
  fi
fi
cat > "$apps/lannet.desktop" <<DESKTOP
[Desktop Entry]
Type=Application
Name=lanNet
Exec="$prefix/lanNet"
Icon=lannet
StartupWMClass=lanNet
Terminal=false
Categories=Network;
DESKTOP
{
  printf '#!/usr/bin/env bash\nset -euo pipefail\n'
  printf 'prefix=%q\napps=%q\nicon=%q\nregistry=%q\n' "$prefix" "$apps" "$icon" "$registry"
  cat <<'UNINSTALL'
if [[ "${1:-}" != --yes ]]; then
  if command -v zenity >/dev/null && [[ -n "${DISPLAY:-}${WAYLAND_DISPLAY:-}" ]]; then
    zenity --question --title=lanNet --text='Remove lanNet? User settings will be kept.' || exit 0
  else
    read -r -p 'Remove lanNet? [y/N] ' answer
    [[ "$answer" == [yY] ]] || exit 0
  fi
fi
if [[ -f "$prefix/.vpn-authorized" ]]; then
  if ! pkexec /bin/sh "$prefix/tun-admin.sh" remove; then
    echo 'Administrator authorization required to remove VPN permission.' >&2
    exit 1
  fi
fi
desktop=$(command -v xdg-user-dir >/dev/null && xdg-user-dir DESKTOP || printf '%s/Desktop' "$HOME")
if [[ -f "$desktop/lanNet.desktop" && ! -L "$desktop/lanNet.desktop" ]] && grep -Fxq "Exec=\"$prefix/lanNet\"" "$desktop/lanNet.desktop"; then rm -f -- "$desktop/lanNet.desktop"; fi
if [[ -f "$registry" && ! -L "$registry" ]] && [[ "$(cat "$registry")" == "$prefix" ]]; then rm -f -- "$registry"; fi
autostart="${XDG_CONFIG_HOME:-$HOME/.config}/autostart/lannet.desktop"
if [[ -f "$autostart" && ! -L "$autostart" ]] && grep -Fxq "Exec=\"$prefix/lanNet\"" "$autostart"; then rm -f -- "$autostart"; fi
rm -f -- "$prefix/.vpn-authorized" "$prefix/tun-admin.sh" "$prefix/lanNet" "$apps/lannet.desktop" "$apps/lannet-uninstall.desktop" "$icon" "$prefix/uninstall.sh"
rmdir -- "$prefix" 2>/dev/null || true
command -v update-desktop-database >/dev/null && update-desktop-database "$apps" || true
UNINSTALL
} > "$prefix/uninstall.sh"
chmod 755 "$prefix/uninstall.sh"
printf '%s\n' "$prefix" > "$registry"
if ((shortcut)); then
  desktop=$(command -v xdg-user-dir >/dev/null && xdg-user-dir DESKTOP || printf '%s/Desktop' "$HOME")
  if [[ -d "$desktop" && ! -e "$desktop/lanNet.desktop" && ! -L "$desktop/lanNet.desktop" ]]; then
    install -m 755 "$apps/lannet.desktop" "$desktop/lanNet.desktop"
  fi
fi
cat > "$apps/lannet-uninstall.desktop" <<DESKTOP
[Desktop Entry]
Type=Application
Name=Uninstall lanNet
Exec="$prefix/uninstall.sh"
Icon=lannet
Terminal=true
Categories=System;
DESKTOP
command -v update-desktop-database >/dev/null && update-desktop-database "$apps" || true
command -v gtk-update-icon-cache >/dev/null && gtk-update-icon-cache -f -t "$data/icons/hicolor" || true
printf 'Installed lanNet: %s\n' "$prefix/lanNet"
if ((!yes)); then
  case "$gui" in
    gtk) "$tmp/ui-$arch" --message "Установка завершена. $vpn_note Запустите lanNet из меню приложений." || true;;
    zenity) zenity --info --title=lanNet --text="Установка завершена.
$vpn_note
Запустите lanNet из меню приложений." || true;;
    kdialog) kdialog --msgbox "Установка завершена. $vpn_note" || true;;
  esac
fi
exit 0
__LANNET_ARCHIVE__
