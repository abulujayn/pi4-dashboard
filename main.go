package main

import (
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const clockPage = 4

var titles = [...]string{"UPTIME", "CPU TEMP", "MEMORY", "DISK", clockPage: "CLOCK"}
var sampleMetrics = [clockPage]string{"1D 02H 03M", "45.5 C", "37% USED", "18% USED"}
var keys = []string{"up", "down", "left", "right", "center", "key1", "key2", "key3"}

func navigate(page int, key string) int {
	switch key {
	case "down", "right", "key2":
		return (page + 1) % len(titles)
	case "up", "left", "key1":
		return (page + len(titles) - 1) % len(titles)
	case "center", "key3":
		return 0
	}
	return page
}

func metric(page int) string {
	switch page {
	case 0:
		b, _ := os.ReadFile("/host/uptime")
		var secs float64
		if n, _ := fmt.Sscan(string(b), &secs); n == 1 && secs >= 0 {
			m := int64(secs) / 60
			return fmt.Sprintf("%dD %02dH %02dM", m/1440, m/60%24, m%60)
		}
	case 1:
		b, err := os.ReadFile("/host/temp")
		t, e := strconv.Atoi(strings.TrimSpace(string(b)))
		if err == nil && e == nil {
			return fmt.Sprintf("%.1f C", float64(t)/1000)
		}
	case 2:
		b, _ := os.ReadFile("/host/meminfo")
		var total, avail int64 = 0, -1
		for _, line := range strings.Split(string(b), "\n") {
			var name, unit string
			var v int64
			if n, _ := fmt.Sscan(line, &name, &v, &unit); n != 3 || unit != "kB" {
				continue
			}
			switch name {
			case "MemTotal:":
				total = v
			case "MemAvailable:":
				avail = v
			}
		}
		if total > 0 && avail >= 0 && avail <= total {
			return fmt.Sprintf("%d%% USED", (total-avail)*100/total)
		}
	case 3:
		var st syscall.Statfs_t
		if syscall.Statfs("/host/disk", &st) == nil && st.Blocks > 0 {
			return fmt.Sprintf("%.0f%% USED", 100*float64(st.Blocks-st.Bfree)/float64(st.Blocks))
		}
	}
	return "UNAVAILABLE"
}

func clockText(now time.Time) string {
	return now.Format("02/01/06 15:04")
}

func clockDate(now time.Time) string {
	return now.Format("02/01/2006")
}

func run() error {
	fake := flag.Bool("fake", false, "simulate inputs and display using fixed samples")
	script := flag.String("keys", "", "comma-separated simulated presses")
	serve := flag.Bool("serve", false, "run real-time notification loop in simulation")
	notifyDir := flag.String("notify-dir", "", "private notification socket and settings directory")
	alertFlash := flag.Bool("alert-flash", true, "flash the OLED before the first alert in a queue")
	live := flag.Bool("live-metrics", false, "use mounted metrics in simulation")
	spi := flag.String("spi", "/dev/panel-spi", "SPI0 CE0 device")
	chip := flag.String("gpio", "/dev/panel-gpio", "BCM header GPIO chip")
	rotation := flag.Int("rotation", 0, "display rotation in degrees (0 or 180)")
	timeout := flag.Duration("timeout", time.Minute, "display inactivity timeout")
	flag.Parse()
	if *timeout <= 0 {
		return fmt.Errorf("timeout must be positive")
	}
	if *rotation != 0 && *rotation != 180 {
		return fmt.Errorf("rotation must be 0 or 180 degrees")
	}
	if (*serve && (!*fake || *notifyDir == "" || *script != "")) || (*fake && !*serve && *notifyDir != "") {
		return fmt.Errorf("simulation needs -fake -serve -notify-dir for real-time notifications")
	}
	now := time.Now()
	c := controls{timeout: *timeout, lastActivity: now, notificationSeconds: loadNotificationDuration(*notifyDir), flashDisabled: !*alertFlash}
	draw := func(now time.Time) ([1024]byte, string) {
		if c.notice != nil || c.settings {
			buf, desc := overlayFrame(&c)
			if *rotation == 180 {
				buf = rotate180(buf)
			}
			return buf, desc
		}
		value := ""
		page := c.page
		if page == clockPage {
			value = fmt.Sprintf("%s | %s", now.Format("15:04"), clockDate(now))
		} else if *fake && !*live {
			value = sampleMetrics[page]
		} else {
			value = metric(page)
		}
		buf := frame(page, value, now)
		if *rotation == 180 {
			buf = rotate180(buf)
		}
		if page != clockPage {
			value += " | " + clockText(now)
		}
		return buf, fmt.Sprintf("PI4 %d/%d | %s | %s", page+1, len(titles), titles[page], value)
	}
	if *fake && !*serve {
		show := func() { buf, s := draw(now); fmt.Printf("%s | frame %x\n", s, checksum(buf)) }
		show()
		if *script != "" {
			for _, k := range strings.Split(*script, ",") {
				if k == "idle" {
					now = now.Add(c.timeout)
					c.scan(now, 0)
					fmt.Println("DISPLAY OFF")
					continue
				}
				var mask byte
				for _, name := range strings.Split(k, "+") {
					found := false
					for i, key := range keys {
						if name == key {
							mask |= 1 << i
							found = true
							break
						}
					}
					if !found {
						return fmt.Errorf("unknown input %q", name)
					}
				}
				for _, sample := range []byte{mask, mask, 0, 0} {
					now = now.Add(50 * time.Millisecond)
					c.scan(now, sample)
				}
				show()
			}
		}
		return nil
	}
	buttons := func() (byte, error) { return 0, nil }
	drawOutput := func(buf [1024]byte, description string) error {
		fmt.Printf("%s | frame %x\n", description, checksum(buf))
		return nil
	}
	setPower := func(on bool) error { return nil }
	drawBar := func(page int, data []byte) error { return nil }
	if !*fake {
		h, err := openPanel(*spi, *chip)
		if err != nil {
			return err
		}
		defer h.close()
		buttons = h.buttons
		drawBar = h.displayPage
		drawOutput = func(buf [1024]byte, _ string) error { return h.display(buf) }
		setPower = func(on bool) error {
			command := byte(0xae)
			if on {
				command = 0xaf
			}
			return h.send(false, []byte{command})
		}
	}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(stop)
	if *notifyDir != "" {
		inbox, closeListener, err := listenNotifications(*notifyDir)
		if err != nil {
			return err
		}
		defer closeListener()
		c.inbox = inbox
	}
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	flashTimer := time.NewTimer(time.Hour)
	flashTimer.Stop()
	defer flashTimer.Stop()
	var refresh time.Time
	lastBar := countdownPixels
	c.lastActivity = time.Now()
	for {
		now := time.Now()
		mask, err := buttons()
		if err != nil {
			return err
		}
		wasAsleep, wasDuration := c.asleep, c.durationSeconds()
		redraw := c.scan(now, mask)
		if c.durationSeconds() != wasDuration {
			if err := saveNotificationDuration(*notifyDir, c.durationSeconds()); err != nil {
				fmt.Fprintln(os.Stderr, "could not save notification setting:", err)
			}
		}
		if !wasAsleep && c.asleep {
			if err := setPower(false); err != nil {
				return err
			}
			fmt.Println("display asleep")
		}
		if !c.asleep && (redraw || c.notice == nil && !c.settings && !now.Before(refresh)) {
			buf, description := draw(now)
			if err := drawOutput(buf, description); err != nil {
				return err
			}
			refresh = now.Add(time.Second)
			lastBar = countdownPixels
		} else if c.notice != nil {
			width := c.countdownWidth(now)
			if width != lastBar {
				page, bar := countdownPage(width, *rotation)
				if err := drawBar(page, bar[:]); err != nil {
					return err
				}
				lastBar = width
			}
		}
		if wasAsleep && !c.asleep {
			// Stage the new framebuffer before waking to avoid flashing old pixels.
			if err := setPower(true); err != nil {
				return err
			}
			fmt.Println("display awake")
		}
		c.noticePresented(time.Now())
		var flashWake <-chan time.Time
		if c.flashPhase != 0 {
			// Wake at the phase boundary rather than rounding up to a GPIO tick.
			flashTimer.Reset(time.Until(c.flashDeadline))
			flashWake = flashTimer.C
		} else {
			flashTimer.Stop()
		}
		select {
		case <-stop:
			return nil
		case <-tick.C:
		case <-flashWake:
		}
	}
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
