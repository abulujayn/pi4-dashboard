# Pi 4 OLED status panel

Go ARM64 application for Waveshare's [1.3inch OLED HAT](https://www.waveshare.com/wiki/1.3inch_OLED_HAT), SKU 13890. It expects the factory four-wire SPI configuration, a 128×64 SH1106 and the Raspberry Pi BCM header controller. Kernel spidev manages chip select.

| Signal | BCM line |
|---|---|
| SCLK / MOSI / CE0 | 11 / 10 / 8 |
| DC / reset | 24 / 25 |
| Up / down / left / right / center | 6 / 19 / 5 / 26 / 13 |
| KEY1 / KEY2 / KEY3 | 21 / 20 / 16 |

Up, left and KEY1 go back. Down, right and KEY2 advance. Center and KEY3 return home. Pages wrap. Inputs request internal pull-ups and use 40 ms debounce. Metrics refresh every second. The top row on the four metric pages shows the Pi’s local date and 24-hour time (DD/MM/YY HH:MM). The fifth page is CLOCK: press Up or Left from UPTIME for a large 24-hour clock with the full date beneath it. The clock page uses the same display timeout. The launcher passes the host timezone to the container, including daylight saving.

## Build and exercise the entry point

Run from this directory as hydro.

~~~sh
podman build -t localhost/pi4-panel .
podman run --rm --network none --read-only --cap-drop all localhost/pi4-panel -fake -keys up,center,down,right,key2,down,down
~~~

The build runs the Go tests. Simulation prints each page and a checksum of the same framebuffer used by the driver. It uses fixed sample metrics unless given -live-metrics; the clock starts at the current local time.

## Check the live interfaces

~~~sh
ls -lZ /dev/spidev* /dev/gpiochip*
ls -l /sys/bus/gpio/devices/
cat /sys/class/thermal/thermal_zone0/type
findmnt -T / -o SOURCE,FSTYPE
findmnt -T . -o SOURCE,FSTYPE
~~~

On pi4 the header controller resolves to fe200000.gpio/gpiochip0. The second chip belongs to the firmware expander. SPI0 CE0 is /dev/spidev0.0. The boot service below reapplies the device-specific driver binding after each boot. Existing device ACLs grant hydro access.

## Run with hardware

From this workspace, run ./run-panel.sh as hydro. It creates a detached container named pi4-panel with the dedicated SELinux process type. To stop it, run podman stop pi4-panel. To resume that container, use podman start pi4-panel. This manual container has no autostart.

The container gets two devices and four read-only metric mounts. The thermal source is the verified cpu-thermal zone. The empty disk-probe directory is on the same Btrfs filesystem as the Pi root. Disk usage is allocated filesystem space as a percentage of total blocks. Memory is (MemTotal minus MemAvailable) divided by MemTotal. Missing metrics display UNAVAILABLE.

## Start the dashboard at boot on pi4

The installed system unit `pi4-dashboard-spi.service` binds only the OLED's
SPI0 CE0 endpoint. The existing udev rules provide its SELinux label and hydro
ACL. The separate user unit `pi4-dashboard.service` runs the existing
`localhost/pi4-panel` image as hydro, using the same confined launcher,
rotation and timeout as the manual installation. It retries startup if the
device is not ready yet. User lingering keeps the manager running without login.

Inspect with `systemctl status pi4-dashboard-spi.service` and
`systemctl --user status pi4-dashboard.service`. Stop the user service before
running the manual container; the two must not open the HAT concurrently.
To disable boot startup, run `systemctl --user disable --now pi4-dashboard.service`
and `sudo systemctl disable pi4-dashboard-spi.service`. This leaves the current
SPI binding and device rules alone. Do not disable lingering if other user
services depend on it.

## Display timeout and wake

The OLED enters SH1106 display-off mode after 60 seconds without a new, debounced press. The panel continues reading the buttons and suspends framebuffer writes. A fresh press wakes the same page. Release it and press again to navigate. Holding a key does not keep the panel awake or repeatedly trigger navigation.

Set `PANEL_TIMEOUT=2m ./run-panel.sh` when creating a container to choose another positive duration. The equivalent Go option is `-timeout 2m`. On the mounted Pi with the 180° display, BCM 6/19/5/26 correspond to viewer up/down/left/right. Display rotation affects only the pixels. Numbered buttons retain their printed identities.

To check it physically, return to UPTIME with a center press, release it, then wait just over 60 seconds. The screen should go dark. Tap KEY2 once to wake on UPTIME, release it, then tap KEY2 again for CPU TEMP. For rollback, the previous 180° container is saved as pi4-panel-before-timeout.

## Display orientation

The Pi launcher selects 180° for this mounting orientation. To start a new container at 0°, use `PANEL_ROTATION=0 ./run-panel.sh`. The Go entry point accepts `-rotation 0` or `-rotation 180` and defaults to 0°. Rotation affects the display pixels only.

The original container is saved as pi4-panel-before-rotation. To restore it, stop the new panel, rename it to a free name, rename pi4-panel-before-rotation to pi4-panel, and run `podman start pi4-panel`.

## SELinux installation and rollback

The installed policy uses Fedora's container-selinux base container template under a dedicated process name. The pi4_oled_device_t label applies to the two HAT device nodes. The driver requests the eight buttons, DC and reset lines. Linux grants access at GPIO chip granularity. SELinux filters the ioctl commands; it cannot constrain the GPIO offsets inside a line request.

To reproduce on this pi4 after verifying the two hardware parent paths above:

~~~sh
sudo semodule -i selinux/pi4_oled.cil
sudo install -m 0644 selinux/99-pi4-oled-label.rules /etc/udev/rules.d/99-pi4-oled-label.rules
sudo udevadm control --reload-rules
sudo chcon -t pi4_oled_device_t /dev/spidev0.0 /dev/gpiochip0
ls -Z /dev/spidev0.0 /dev/gpiochip*
./run-panel.sh
~~~

The udev rule matches each device's hardware parent for future add events. On this boot a synthetic change event left the existing labels untouched, so the install commands explicitly label the current nodes. Future device recreation has not been physically tested.

To remove only the panel container, label rule and policy:

~~~sh
podman stop pi4-panel
podman rm pi4-panel
sudo rm /etc/udev/rules.d/99-pi4-oled-label.rules
sudo udevadm control --reload-rules
sudo restorecon -v /dev/spidev0.0 /dev/gpiochip0
ls -Z /dev/spidev0.0 /dev/gpiochip0
sudo semodule -r pi4_oled
~~~

On this installation the original node types were usb_device_t for SPI and gpio_device_t for GPIO. Verify these after restorecon and before removing the module. This rollback leaves the pre-existing ACL rule and SPI configuration in place.

## Physical check

Look for PI4 at upper left, the date and time between PI4 and 1/5, UPTIME above a duration, and UP/DOWN  CENTER HOME at the bottom. Press KEY2 once. The page should change to 2/5, CPU TEMP, with a temperature in C (or UNAVAILABLE). Press the joystick center to return to UPTIME. If the output is blank, clipped, inverted or rotated, report what you see. The board's solder configuration and panel orientation require physical confirmation.

## OLED notifications

A local process running as the dashboard's Unix user can send a message to
the dashboard's private Unix socket. The container still has no network
access. From this checkout, an example separate sender is:

~~~sh
./examples/notify.py 'First notification' 'Second notification'
./examples/notify.py --footer 'pi4-dashboard/main' '3 commits pushed'
~~~

The sender enqueues both immediately; it does not need to wait between
messages. For a plain message, the dashboard accepts one printable ASCII line (up to
84 bytes before the newline, as long as it fits four 21-character rows) per
stream connection at `${XDG_STATE_HOME:-$HOME/.local/state}/pi4-dashboard/notify.sock`.
For optional secondary text, send `MESSAGE<TAB>FOOTER<LF>`. The footer is
one line of up to 21 printable ASCII bytes; the body has the same limit
and wraps independently. Without a footer, the body uses the whole area.
A sender should read the one-line reply: `OK` means queued; `ERR ...` means
not accepted. Up to 32 messages can wait behind the displayed notification.
The queue is in memory and is cleared when the dashboard restarts.
Messages are rendered uppercase and are not written to the live service log.

A notification wakes the OLED if it was asleep. The entire screen flashes 15
times over about 2.5 seconds before the first message in each queue. Other
messages appear immediately after the previous one. Each message gets the full display time (30 seconds by default)
from when its text appears, unless you press a button to dismiss it. Set
`PANEL_ALERT_FLASH=false` in the launcher environment to disable flashing
without disabling alerts.
A dismissal advances the queue without moving the underlying dashboard page.
When the queue drains, the OLED goes back to sleep if it was asleep, or returns
to its previous page with its prior idle time remaining.

Hold **KEY1 and KEY3 together** until **NOTIFY SETTINGS** opens.
Left/right (or KEY1/KEY2) adjust the duration slider from 2 to 30 seconds,
in one-second steps. Press the joystick centre or KEY3 to return. The setting
is saved in the private dashboard state directory and survives a restart.

For a hardware-free check using the same queue, renderer and timer:

~~~sh
state=$(mktemp -d)
podman run --rm --network none --read-only -v "$state:/notify:Z" \
  localhost/pi4-panel -fake -serve -timeout 2s -notify-dir /notify
# In a second shell, use the same directory path printed by echo "$state":
./examples/notify.py --socket /path/to/state/notify.sock 'First' 'Second'
~~~

The dashboard adds no heading. Shorter messages use larger glyphs; long
ones use an intermediate size before falling back to the smallest font.
Multiline alerts and their footer share a left edge; one-line alerts stay
centered. Put secondary details in the compact optional footer
to keep the main message short and readable. A thin bar at the bottom drains
over the active message's display time and resets for the next message. Only
the bar's OLED page is refreshed while it counts down.

For real GitHub push alerts, see the [configurable push watcher](github-push-watcher/README.md).
