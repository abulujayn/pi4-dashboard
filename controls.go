package main

import "time"

const (
	defaultNotificationSeconds = 30
	minNotificationSeconds     = 2
	maxNotificationSeconds     = 30
	notificationFlashPhases    = 30 // fifteen on/off pulses (about five seconds)
	notificationFlashStep      = 84 * time.Millisecond
	settingsChord              = 1<<5 | 1<<7 // KEY1 + KEY3
)

type controls struct {
	page                  int
	timeout               time.Duration
	lastActivity, changed time.Time
	asleep, untilRelease  bool
	candidate, stable     byte

	inbox               <-chan notification
	notice              *notification
	noticeStarted       time.Time
	noticeDeadline      time.Time
	flashPhase          int
	flashDisabled       bool
	flashDeadline       time.Time
	returnAsleep        bool
	notificationSeconds int
	settings            bool
}

func (c *controls) durationSeconds() int {
	if c.notificationSeconds < minNotificationSeconds || c.notificationSeconds > maxNotificationSeconds {
		return defaultNotificationSeconds
	}
	return c.notificationSeconds
}

// Start the countdown only after the frame has reached the display backend.
func (c *controls) noticePresented(now time.Time) {
	if c.flashPhase != 0 {
		if c.flashDeadline.IsZero() {
			c.flashDeadline = now.Add(notificationFlashStep)
		}
		return
	}
	if c.notice != nil && c.noticeDeadline.IsZero() {
		c.noticeDeadline = now.Add(time.Duration(c.durationSeconds()) * time.Second)
	}
}

func (c *controls) nextNotice() bool {
	select {
	case item := <-c.inbox:
		c.notice = &item
		c.noticeDeadline = time.Time{}
		return true
	default:
		return false
	}
}

// scan accepts raw active-high presses after the GPIO polarity conversion.
func (c *controls) scan(now time.Time, mask byte) bool {
	if mask != c.candidate {
		c.candidate, c.changed = mask, now
	}
	var pressed byte
	if c.stable != c.candidate && now.Sub(c.changed) >= 40*time.Millisecond {
		pressed = mask &^ c.stable
		c.stable = mask
		if mask == 0 {
			c.untilRelease = false
		}
	}
	if c.flashPhase != 0 {
		if c.flashDeadline.IsZero() || now.Before(c.flashDeadline) {
			return false
		}
		c.flashPhase = (c.flashPhase + 1) % (notificationFlashPhases + 1)
		c.flashDeadline = time.Time{}
		return true
	}
	if c.notice != nil {
		dismissed := pressed != 0 && !c.untilRelease
		if !dismissed && (c.noticeDeadline.IsZero() || now.Before(c.noticeDeadline)) {
			return false
		}
		if dismissed {
			c.untilRelease = true
		}
		if c.nextNotice() {
			return true
		}
		c.notice = nil
		c.asleep = c.returnAsleep
		// Notifications are overlays, not normal dashboard interaction.
		// Preserve the previous page and its remaining idle time.
		c.lastActivity = c.lastActivity.Add(now.Sub(c.noticeStarted))
		return true
	}

	redraw := false
	if pressed != 0 && !c.untilRelease {
		c.lastActivity = now
		switch {
		case c.asleep:
			c.asleep = false
			c.untilRelease = true
			redraw = true
		case !c.settings && mask&settingsChord == settingsChord:
			c.settings = true
			c.untilRelease = true
			redraw = true
		default:
			for i, key := range keys {
				if pressed&(1<<i) == 0 {
					continue
				}
				if c.settings {
					switch key {
					case "up", "right", "key2":
						c.notificationSeconds = min(c.durationSeconds()+1, maxNotificationSeconds)
					case "down", "left", "key1":
						c.notificationSeconds = max(c.durationSeconds()-1, minNotificationSeconds)
					case "center", "key3":
						c.settings = false
					}
				} else {
					c.page = navigate(c.page, key)
				}
				redraw = true
				break
			}
		}
	}
	if !c.asleep && now.Sub(c.lastActivity) >= c.timeout {
		c.asleep = true
	}
	if c.nextNotice() {
		c.noticeStarted, c.returnAsleep = now, c.asleep
		if !c.flashDisabled {
			c.flashPhase = 1
		}
		c.asleep = false
		return true
	}
	return redraw
}
