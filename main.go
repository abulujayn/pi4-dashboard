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
	now := time.Now()
	c := controls{timeout: *timeout, lastActivity: now}
	draw := func(now time.Time) ([1024]byte, string) {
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
	if *fake {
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
	h, err := openPanel(*spi, *chip)
	if err != nil {
		return err
	}
	defer h.close()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(stop)
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	var refresh time.Time
	c.lastActivity = time.Now()
	for {
		now := time.Now()
		mask, err := h.buttons()
		if err != nil {
			return err
		}
		wasAsleep := c.asleep
		redraw := c.scan(now, mask)
		if wasAsleep != c.asleep {
			command := byte(0xaf)
			if c.asleep {
				command = 0xae
			}
			if err := h.send(false, []byte{command}); err != nil {
				return err
			}
			if c.asleep {
				fmt.Println("display asleep")
			} else {
				fmt.Println("display awake")
			}
		}
		if !c.asleep && (redraw || !now.Before(refresh)) {
			buf, _ := draw(now)
			if err := h.display(buf); err != nil {
				return err
			}
			refresh = now.Add(time.Second)
		}
		select {
		case <-stop:
			return nil
		case <-tick.C:
		}
	}
}
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
