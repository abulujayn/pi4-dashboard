package main

import "time"

type controls struct {
	page, rotation        int
	timeout               time.Duration
	lastActivity, changed time.Time
	asleep, untilRelease  bool
	candidate, stable     byte
}

func viewerKey(index, rotation int) string {
	if rotation == 180 && index < 4 {
		index ^= 1
	}
	return keys[index]
}

// scan accepts raw active-high presses after the GPIO polarity conversion.
func (c *controls) scan(now time.Time, mask byte) (redraw bool) {
	if mask != c.candidate {
		c.candidate, c.changed = mask, now
	}
	if c.stable != c.candidate && now.Sub(c.changed) >= 40*time.Millisecond {
		pressed := mask &^ c.stable
		c.stable = mask
		if mask == 0 {
			c.untilRelease = false
		}
		if pressed != 0 {
			c.lastActivity = now
			if c.asleep {
				c.asleep = false
				c.untilRelease = true
				return true
			}
			if c.untilRelease {
				return false
			}
			for i := range keys {
				if pressed&(1<<i) != 0 {
					key := viewerKey(i, c.rotation)
					c.page = navigate(c.page, key)
					return true
				}
			}
		}
	}
	if !c.asleep && now.Sub(c.lastActivity) >= c.timeout {
		c.asleep = true
	}
	return false
}
