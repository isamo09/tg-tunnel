#!/usr/bin/env bash
# Self-extracting per-user installer. No root privileges are needed to install.
set -euo pipefail
prefix="${XDG_DATA_HOME:-$HOME/.local/share}/lanNet"
data="${XDG_DATA_HOME:-$HOME/.local/share}"
yes=0
advanced=0
while (($#)); do
  case "$1" in
    --yes) yes=1;;
    --advanced) advanced=1;;
    --prefix) shift; prefix="${1:?missing installation folder}"; advanced=1;;
    --help) printf 'lanNet installer: --yes --advanced --prefix /absolute/path\n'; exit 0;;
    *) echo "Unknown option: $1" >&2; exit 2;;
  esac
  shift
done
if (( EUID == 0 )); then echo 'Run the installer as your regular user, without sudo.' >&2; exit 1; fi
case "$(uname -m)" in x86_64) arch=amd64;; aarch64|arm64) arch=arm64;; *) echo 'Unsupported architecture' >&2; exit 1;; esac
if ((!yes)); then
  if command -v zenity >/dev/null && [[ -n "${DISPLAY:-}${WAYLAND_DISPLAY:-}" ]]; then
    if ((!advanced)); then
      answer=$(zenity --question --title=lanNet --text="Install lanNet in $prefix?" --ok-label=Install --cancel-label=Cancel --extra-button=Advanced) || {
        [[ "$answer" == Advanced ]] || exit 0
        advanced=1
      }
      [[ "$answer" == Advanced ]] && advanced=1
    fi
    if ((advanced)); then
      prefix=$(zenity --file-selection --directory --title='Select lanNet installation folder' --filename="$prefix/") || exit 0
    fi
  else
    printf 'Install lanNet in %s? [Y/n/a=advanced] ' "$prefix"
    read -r answer
    case "$answer" in n|N) exit 0;; a|A) printf 'Absolute installation folder: '; read -r prefix;; esac
  fi
fi
# Reject special desktop-entry/shell characters. Spaces and Unicode are fine.
valid_path() { [[ "$1" == /* && "$1" != / && "$1" != *[$'\n\r\t"\\$\x60%']* ]]; }
valid_path "$prefix" && valid_path "$data" || { echo 'Invalid installation folder' >&2; exit 1; }
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
line=$(awk '/^__LANNET_ARCHIVE__$/ {print NR+1; exit}' "$0")
tail -n +"$line" "$0" | tar -xz -C "$tmp"
test -f "$tmp/$arch"
test -f "$tmp/icon.png"
apps="$data/applications"
icon="$data/icons/hicolor/256x256/apps/lannet.png"
# refuse to overwrite unrelated files or follow links at installation targets.
mkdir -p -- "$prefix" "$apps" "$(dirname "$icon")"
for path in "$prefix/lanNet" "$prefix/uninstall.sh" "$icon" "$apps/lannet.desktop" "$apps/lannet-uninstall.desktop"; do
  [[ ! -L "$path" ]] || { echo "Refusing symbolic link: $path" >&2; exit 1; }
done
install -m 755 "$tmp/$arch" "$prefix/lanNet"
install -m 644 "$tmp/icon.png" "$icon"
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
  printf 'prefix=%q\napps=%q\nicon=%q\n' "$prefix" "$apps" "$icon"
  cat <<'UNINSTALL'
if [[ "${1:-}" != --yes ]]; then
  if command -v zenity >/dev/null && [[ -n "${DISPLAY:-}${WAYLAND_DISPLAY:-}" ]]; then
    zenity --question --title=lanNet --text='Remove lanNet? User settings will be kept.' || exit 0
  else
    read -r -p 'Remove lanNet? [y/N] ' answer
    [[ "$answer" == [yY] ]] || exit 0
  fi
fi
rm -f -- "$prefix/lanNet" "$apps/lannet.desktop" "$apps/lannet-uninstall.desktop" "$icon" "$prefix/uninstall.sh"
rmdir -- "$prefix" 2>/dev/null || true
command -v update-desktop-database >/dev/null && update-desktop-database "$apps" || true
UNINSTALL
} > "$prefix/uninstall.sh"
chmod 755 "$prefix/uninstall.sh"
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
exit 0
__LANNET_ARCHIVE__
