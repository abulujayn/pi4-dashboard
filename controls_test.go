package main

import (
	"testing"
	"time"
)

func TestNavigationAndInactivity(t *testing.T) {

	now := time.Unix(0, 0)
	c := controls{timeout: time.Minute, lastActivity: now}
	sample := func(mask byte) { c.scan(now, mask); now = now.Add(40 * time.Millisecond); c.scan(now, mask) }
	press := func(m byte) { sample(m); sample(0) }
	sample(1 << 6)
	if c.page != 1 {
		t.Fatal("KEY2 advance")
	}
	now = c.lastActivity.Add(time.Minute - time.Nanosecond)
	c.scan(now, 1<<6)
	if c.asleep {
		t.Fatal("early sleep")
	}
	now = now.Add(time.Nanosecond)
	c.scan(now, 1<<6)
	if !c.asleep {
		t.Fatal("held button prevented sleep")
	}
	sample(1 << 6)
	if !c.asleep {
		t.Fatal("held button woke screen")
	}
	sample(0)
	sample(1 << 6)
	if c.asleep || c.page != 1 {
		t.Fatal("wake navigated")
	}
	sample(1<<5 | 1<<6)
	if c.page != 1 {
		t.Fatal("overlapping wake press navigated")
	}
	sample(0)
	press(1 << 6)
	if c.page != 2 {
		t.Fatal("second press ignored")
	}
	press(1 << 0)
	if c.page != 1 {
		t.Fatal("up must select previous page")
	}
}

func TestRawJoystickNavigation(t *testing.T) {
	// Raw mask order follows the BCM line request in openPanel.
	for i, want := range []int{clockPage, 1, clockPage, 1} {
		now := time.Unix(0, 0)
		c := controls{timeout: time.Minute, lastActivity: now}
		c.scan(now, 1<<i)
		c.scan(now.Add(40*time.Millisecond), 1<<i)
		if c.page != want {
			t.Errorf("joystick bit %d: got page %d, want %d", i, c.page, want)
		}
	}
}
