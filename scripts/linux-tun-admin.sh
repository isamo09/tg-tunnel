#!/bin/sh
# Called by pkexec only after explicit user consent during installation/removal.
set -eu
PATH=/usr/sbin:/usr/bin:/sbin:/bin
export PATH
test "$(id -u)" = 0
uid=${PKEXEC_UID:-}
case "$uid" in ''|*[!0-9]*|0) exit 2;; esac
user=$(id -nu "$uid")
case "$user" in ''|*[!a-zA-Z0-9_.-]*) exit 2;; esac
rule="/etc/polkit-1/rules.d/49-lannet-$uid.rules"
helper=/usr/libexec/lannet/tun-helper
policy=/usr/share/polkit-1/actions/org.lannet.tun.policy
case "${1:-}" in
 install)
  test -n "${2:-}" && test -f "$2"
  # Fixed root-owned locations only. Never grant a shell, ip, or user binary.
  install -d -o root -g root -m 755 /usr/libexec/lannet
  test -d /etc/polkit-1/rules.d && test -d /usr/share/polkit-1/actions
  install -o root -g root -m 755 "$2" "$helper"
  tmp=$(mktemp /usr/share/polkit-1/actions/.lannet.XXXXXX)
  cat > "$tmp" <<'POLICY'
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE policyconfig PUBLIC "-//freedesktop//DTD PolicyKit Policy Configuration 1.0//EN" "http://www.freedesktop.org/standards/PolicyKit/1/policyconfig.dtd">
<policyconfig>
  <vendor>lanNet</vendor>
  <action id="org.lannet.tun">
    <description>Configure lanNet local VPN</description>
    <message>Administrator authentication is required to configure lanNet TUN</message>
    <defaults>
      <allow_any>auth_admin</allow_any>
      <allow_inactive>auth_admin</allow_inactive>
      <allow_active>auth_admin</allow_active>
    </defaults>
    <annotate key="org.freedesktop.policykit.exec.path">/usr/libexec/lannet/tun-helper</annotate>
  </action>
</policyconfig>
POLICY
  chmod 644 "$tmp"; mv -f "$tmp" "$policy"
  tmp=$(mktemp /etc/polkit-1/rules.d/.lannet.XXXXXX)
  printf 'polkit.addRule(function(action, subject) { if (action.id === "org.lannet.tun" && subject.local && subject.active && subject.user === "%s") { return polkit.Result.YES; } });\n' "$user" > "$tmp"
  chmod 644 "$tmp"; mv -f "$tmp" "$rule"
  ;;
 remove)
  rm -f "$rule"
  # Other explicitly authorized users may still use the same fixed helper.
  set -- /etc/polkit-1/rules.d/49-lannet-*.rules
  if [ ! -e "$1" ]; then
   rm -f "$helper" "$policy"
   rmdir /usr/libexec/lannet 2>/dev/null || :
  fi
  ;;
 *) exit 2;;
esac
