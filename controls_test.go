package main

import (
	"testing"
	"time"
)

func TestNavigationAndInactivity(t *testing.T) {
	for _, rotation := range []int{0, 180} {
		now := time.Unix(0, 0)
		c := controls{rotation: rotation, timeout: time.Minute, lastActivity: now}
		sample := func(mask byte) { c.scan(now, mask); now = now.Add(40 * time.Millisecond); c.scan(now, mask) }
		press := func(m byte) { sample(m); sample(0) }
		want := []string{"up", "down", "left", "right", "center", "key1", "key2", "key3"}
		if rotation == 180 {
			copy(want, []string{"down", "up", "right", "left"})
		}
		for i, key := range want {
			if got := viewerKey(i, rotation); got != key {
				t.Fatalf("rotation %d key %d: got %s want %s", rotation, i, got, key)
			}
		}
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
		expected := 1
		if rotation == 180 {
			expected = 3
		}
		if c.page != expected {
			t.Fatal("viewer navigation")
		}
	}
}
