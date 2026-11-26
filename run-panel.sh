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
exec podman run -d --name pi4-panel --network none --read-only --cap-drop all \
    --security-opt no-new-privileges --security-opt label=type:pi4_oled.process \
    --device "$spi:/dev/panel-spi:rw" --device "$gpio:/dev/panel-gpio:rw" \
    -v /proc/uptime:/host/uptime:ro -v /proc/meminfo:/host/meminfo:ro \
    -v /sys/class/thermal/thermal_zone0/temp:/host/temp:ro \
    -v "$PWD/disk-probe:/host/disk:ro,Z" localhost/pi4-panel -rotation "${PANEL_ROTATION:-180}" -timeout "${PANEL_TIMEOUT:-60s}"
