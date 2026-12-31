#!/bin/sh
set -eu
PATH=/usr/sbin:/usr/bin:/sbin:/bin
export PATH
name=$1
uid=$2
case "$name" in tgtun*) ;; *) exit 2;; esac
number=${name#tgtun}
case "$number" in ''|*[!0-9]*) exit 2;; esac
test "${#number}" -le 6
test "$(/usr/bin/id -u)" = 0
case "$uid" in ''|*[!0-9]*) exit 2;; esac
test "$uid" = "${PKEXEC_UID:-}"
ip tuntap add dev "$name" mode tun user "$uid"
cleanup() {
  trap - EXIT
  ip link set dev "$name" down 2>/dev/null || :
  tries=0
  until ip tuntap del dev "$name" mode tun 2>/dev/null; do
    tries=$((tries+1))
    [ "$tries" -lt 10 ] || return 1
    sleep 0.1
  done
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM
ip addr add 10.231.0.2/30 dev "$name"
ip link set dev "$name" mtu 1500 up
printf 'ready\n'
IFS= read -r mode
case "$mode" in v4|v6) ;; *) exit 2;; esac
for route in 0.0.0.0/1 128.0.0.0/1; do
  test -z "$(ip -4 route show exact "$route")"
done
if [ "$mode" = v6 ]; then
  for route in ::/1 8000::/1; do test -z "$(ip -6 route show exact "$route")"; done
fi
if [ "$mode" = v6 ]; then ip -6 addr add fd82:7467:7475::2/64 dev "$name"; fi
for route in 0.0.0.0/1 128.0.0.0/1; do ip -4 route add "$route" dev "$name"; done
if [ "$mode" = v6 ]; then
  for route in ::/1 8000::/1; do ip -6 route add "$route" dev "$name"; done
fi
printf 'configured\n'
# EOF when the GUI exits, crashes, or stops the tunnel.
IFS= read -r stop || :
