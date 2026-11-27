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
	}{{0, "up", clockPage}, {clockPage, "down", 0}, {3, "right", clockPage}, {clockPage, "left", 3}, {0, "right", 1}, {1, "left", 0}, {clockPage, "center", 0}, {0, "key1", clockPage}, {1, "key2", 2}, {clockPage, "key3", 0}} {
		if got := navigate(c.from, c.key); got != c.want {
			t.Errorf("%s from %d got %d want %d", c.key, c.from, got, c.want)
		}
	}
}
var sampleTime = time.Date(2026, 11, 27, 15, 35, 0, 0, time.UTC)

func TestFrame(t *testing.T) {
	a := frame(0, "1D", sampleTime)
	if a == ([1024]byte{}) || a == frame(0, "2D", sampleTime) || a == frame(1, "1D", sampleTime) {
		t.Fatal("frame did not track text changes")
	}
	if unsafe.Sizeof(handleRequest{}) != 364 {
		t.Fatal("GPIO ABI mismatch")
	}
}

func TestRotation(t *testing.T) {
	src := frame(2, "37% USED", sampleTime)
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
		if page == clockPage {
			continue
		}
		a := frame(page, "1D", now)
		b := frame(page, "1D", now.Add(time.Minute))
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

func TestClockPage(t *testing.T) {
	now := time.Date(2026, 11, 27, 8, 8, 0, 0, time.UTC)
	if got, want := clockDate(now), "27/11/2026"; got != want {
		t.Fatalf("clock date = %q, want %q", got, want)
	}
	b := frame(clockPage, "", now)
	// The two colon dots are four pixels high and stay between the time digits.
	for _, y := range []int{27, 30, 39, 42} {
		for x := 62; x < 66; x++ {
			if b[(y/8)*128+x]&(1<<(y%8)) == 0 {
				t.Fatalf("large colon missing pixel (%d,%d)", x, y)
			}
		}
	}
	// The first digit (2) has a lit pixel in its top stroke, doubled vertically.
	for _, y := range []int{49, 50} {
		if b[(y/8)*128+9]&(1<<(y%8)) == 0 {
			t.Fatalf("enlarged date missing a pixel on row %d", y)
		}
	}
	nextMinute := frame(clockPage, "", now.Add(time.Minute))
	nextDate := frame(clockPage, "", now.AddDate(0, 0, 1))
	var timeChanged, dateChanged bool
	for i := range b {
		if b[i] != nextMinute[i] {
			if i/128 < 2 || i/128 > 5 {
				t.Fatal("a minute change modified pixels outside the time area")
			}
			timeChanged = true
		}
		if b[i] != nextDate[i] {
			if i/128 < 6 {
				t.Fatal("a date change modified pixels above the date area")
			}
			dateChanged = true
		}
	}
	if !timeChanged || !dateChanged {
		t.Fatal("dedicated clock frame did not update time and date independently")
	}
}
