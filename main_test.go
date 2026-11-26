package main

import (
	"testing"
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
	a := frame(0, "1D")
	if a == ([1024]byte{}) || a == frame(0, "2D") || a == frame(1, "1D") {
		t.Fatal("frame did not track text changes")
	}
	if unsafe.Sizeof(handleRequest{}) != 364 {
		t.Fatal("GPIO ABI mismatch")
	}
}

func TestRotation(t *testing.T) {
	src := frame(2, "37% USED")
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
