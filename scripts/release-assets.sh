#!/usr/bin/env bash
# CI artifact names are internal; published names are canonical lanNet.
set -euo pipefail
dir="$1"
version="$2"
checksum="${3:-SHA256SUMS.txt}"
cd "$dir"
shopt -s nullglob
legacy=0
[[ "$version" != v1.0.4 ]] || legacy=1
for source in tg-tunnel-*; do
  [[ -f "$source" ]] || continue
  suffix="${source#tg-tunnel-}"
  suffix="${suffix//darwin/macos}"
  if [[ "$suffix" == debug.apk && ( -f tg-tunnel-android.apk || -f lanNet-android.apk ) ]]; then
    # The signed APK is already published under its real name.
    if ((!legacy)); then rm -- "$source"; fi
    continue
  fi
  dest="lanNet-$suffix"
  if ((legacy)); then cp -- "$source" "$dest"; else mv -- "$source" "$dest"; fi
done
files=(lanNet-*)
if ((legacy)); then files+=(tg-tunnel-*); fi
(("${#files[@]}" > 0))
sha256sum "${files[@]}" > "$checksum"
