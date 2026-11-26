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

var titles = []string{"UPTIME", "CPU TEMP", "MEMORY", "DISK"}
var keys = []string{"up", "down", "left", "right", "center", "key1", "key2", "key3"}

func navigate(page int, key string) int {
	switch key {
	case "down", "right", "key2":
		return (page + 1) % 4
	case "up", "left", "key1":
		return (page + 3) % 4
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

func run() error {
	fake := flag.Bool("fake", false, "simulate inputs and display using fixed samples")
	script := flag.String("keys", "", "comma-separated simulated presses")
	live := flag.Bool("live-metrics", false, "use mounted metrics in simulation")
	spi := flag.String("spi", "/dev/panel-spi", "SPI0 CE0 device")
	chip := flag.String("gpio", "/dev/panel-gpio", "BCM header GPIO chip")
	rotation := flag.Int("rotation", 0, "display rotation in degrees (0 or 180)")
	flag.Parse()
	if *rotation != 0 && *rotation != 180 {
		return fmt.Errorf("rotation must be 0 or 180 degrees")
	}
	page := 0
	draw := func() ([1024]byte, string) {
		value := ""
		if *fake && !*live {
			value = []string{"1D 02H 03M", "45.5 C", "37% USED", "18% USED"}[page]
		} else {
			value = metric(page)
		}
		buf := frame(page, value)
		if *rotation == 180 {
			buf = rotate180(buf)
		}
		return buf, fmt.Sprintf("PI4 %d/4 | %s | %s", page+1, titles[page], value)
	}
	if *fake {
		show := func() { buf, s := draw(); fmt.Printf("%s | frame %x\n", s, checksum(buf)) }
		show()
		if *script != "" {
			for _, k := range strings.Split(*script, ",") {
				valid := false
				for _, name := range keys {
					if k == name {
						valid = true
					}
				}
				if !valid {
					return fmt.Errorf("unknown input %q", k)
				}
				page = navigate(page, k)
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
	var candidate, stable byte
	var changed, refresh time.Time
	for {
		now := time.Now()
		if !now.Before(refresh) {
			buf, _ := draw()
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
		mask, e := h.buttons()
		if e != nil {
			return e
		}
		if mask != candidate {
			candidate = mask
			changed = time.Now()
		} else if mask != stable && time.Since(changed) >= 40*time.Millisecond {
			pressed := mask &^ stable
			stable = mask
			for i, key := range keys {
				if pressed&(1<<i) != 0 {
					page = navigate(page, key)
					refresh = time.Time{}
					break
				}
			}
		}
	}
}
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
