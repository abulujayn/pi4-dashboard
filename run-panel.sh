#!/bin/sh
set -eu
cd "$(dirname "$0")"
spi=/dev/spidev0.0
gpio=
for d in /sys/bus/gpio/devices/gpiochip*; do
    case "$(readlink -f "$d")" in
        */fe200000.gpio/gpiochip*) gpio=/dev/${d##*/} ;;
    esac
done
test -c "$spi" && test -c "$gpio" || { echo "HAT devices unavailable" >&2; exit 1; }
case "${1:-}" in
    '') set -- -d --name pi4-panel ;;
    --foreground) set -- --rm --name pi4-panel-boot ;;
    *) echo "Usage: $0 [--foreground]" >&2; exit 2 ;;
esac
test -r "$spi" && test -w "$spi" && test -r "$gpio" && test -w "$gpio" ||
    { echo "HAT device permissions unavailable" >&2; exit 1; }
state=${XDG_STATE_HOME:-"$HOME/.local/state"}/pi4-dashboard
test ! -L "$state" || { echo "Notification directory must not be a symlink" >&2; exit 1; }
mkdir -p -m 700 -- "$state"
test "$(stat -c '%u:%a' -- "$state")" = "$(id -u):700" || {
    echo "Notification directory must be owner-only (0700): $state" >&2
    exit 1
}
exec podman run "$@" --network none --tz=local --read-only --cap-drop all \
    --security-opt no-new-privileges --security-opt label=type:pi4_oled.process \
    --device "$spi:/dev/panel-spi:rw" --device "$gpio:/dev/panel-gpio:rw" \
    -v /proc/uptime:/host/uptime:ro -v /proc/meminfo:/host/meminfo:ro \
    -v /sys/class/thermal/thermal_zone0/temp:/host/temp:ro \
    -v "$PWD/disk-probe:/host/disk:ro,Z" -v "$state:/run/panel-notify:rw,Z" \
    localhost/pi4-panel -rotation "${PANEL_ROTATION:-180}" -timeout "${PANEL_TIMEOUT:-60s}" \
    -alert-flash="${PANEL_ALERT_FLASH:-true}" -notify-dir /run/panel-notify
