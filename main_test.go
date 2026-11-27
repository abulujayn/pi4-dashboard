package main

import (
	"testing"
	"time"
	"unsafe"
)

func TestControls(t *testing.T) {
	for _, c := range []struct {
		from int
		key  string
		want int
	}{{0, "up", 3}, {3, "down", 0}, {0, "right", 1}, {1, "left", 0}, {2, "center", 0}, {0, "key1", 3}, {1, "key2", 2}, {3, "key3", 0}} {
		if got := navigate(c.from, c.key); got != c.want {
			t.Errorf("%s from %d got %d want %d", c.key, c.from, got, c.want)
		}
	}
}
func TestFrame(t *testing.T) {
	a := frame(0, "1D", "27/11/26 15:35")
	if a == ([1024]byte{}) || a == frame(0, "2D", "27/11/26 15:35") || a == frame(1, "1D", "27/11/26 15:35") {
		t.Fatal("frame did not track text changes")
	}
	if unsafe.Sizeof(handleRequest{}) != 364 {
		t.Fatal("GPIO ABI mismatch")
	}
}

func TestRotation(t *testing.T) {
	src := frame(2, "37% USED", "27/11/26 15:35")
	dst := rotate180(src)
	pixel := func(b *[1024]byte, x, y int) bool {
		return b[(y/8)*128+x]&(1<<(y%8)) != 0
	}
	for y := 0; y < 64; y++ {
		for x := 0; x < 128; x++ {
			if pixel(&dst, 127-x, 63-y) != pixel(&src, x, y) {
				t.Fatalf("incorrect rotation at (%d,%d)", x, y)
			}
		}
	}
}

func TestClock(t *testing.T) {
	canberraSummer := time.FixedZone("AEDT", 11*60*60)
	now := time.Date(2026, 11, 27, 13, 0, 0, 0, time.UTC).In(canberraSummer)
	if got, want := clockText(now), "28/11/26 00:00"; got != want {
		t.Fatalf("clockText = %q, want %q", got, want)
	}
	for page := range titles {
		a := frame(page, "1D", clockText(now))
		b := frame(page, "1D", clockText(now.Add(time.Minute)))
		if a == b {
			t.Fatalf("clock did not change with the minute on page %d", page)
		}
		// The colon is at character 11 and the last digit ends before the page counter.
		if got, want := a[22+11*6+2], byte(1<<4|1<<7); got != want {
			t.Fatalf("clock colon was not rendered on page %d", page)
		}
		for _, x := range []int{19, 20, 21, 105, 106, 107} {
			if a[x]|(a[x+128]&1) != 0 {
				t.Fatalf("clock header lacks spacing at column %d", x)
			}
		}
	}
}
