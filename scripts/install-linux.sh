#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
bin="$HOME/.local/bin/tg-tunnel"
icon="$HOME/.local/share/icons/hicolor/256x256/apps/tg-tunnel.png"
shortcut="$HOME/.local/share/applications/tg-tunnel.desktop"
mkdir -p "$(dirname "$bin")" "$(dirname "$icon")" "$(dirname "$shortcut")"
install -m 755 tg-tunnel "$bin"
install -m 644 icon.png "$icon"
cat > "$shortcut" <<DESKTOP
[Desktop Entry]
Type=Application
Name=TG Tunnel
Exec="$bin" -open-browser
Icon=$icon
Terminal=true
Categories=Network;
DESKTOP
printf 'TG Tunnel installed: %s\n' "$bin"
