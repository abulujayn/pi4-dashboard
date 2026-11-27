package main

import (
	"fmt"
	"hash/crc32"
	"math/bits"
	"time"
)

func checksum(b [1024]byte) uint32 { return crc32.ChecksumIEEE(b[:]) }

// Five vertical columns per glyph. Bit zero is the top pixel.
var glyph = map[rune][5]byte{
	'A': {126, 9, 9, 9, 126}, 'B': {127, 73, 73, 73, 54}, 'C': {62, 65, 65, 65, 34}, 'D': {127, 65, 65, 34, 28}, 'E': {127, 73, 73, 73, 65}, 'F': {127, 9, 9, 9, 1}, 'G': {62, 65, 73, 73, 122}, 'H': {127, 8, 8, 8, 127}, 'I': {0, 65, 127, 65, 0}, 'J': {32, 64, 65, 63, 1}, 'K': {127, 8, 20, 34, 65}, 'L': {127, 64, 64, 64, 64}, 'M': {127, 2, 12, 2, 127}, 'N': {127, 4, 8, 16, 127}, 'O': {62, 65, 65, 65, 62}, 'P': {127, 9, 9, 9, 6}, 'Q': {62, 65, 81, 33, 94}, 'R': {127, 9, 25, 41, 70}, 'S': {38, 73, 73, 73, 50}, 'T': {1, 1, 127, 1, 1}, 'U': {63, 64, 64, 64, 63}, 'V': {31, 32, 64, 32, 31}, 'W': {127, 32, 24, 32, 127}, 'X': {99, 20, 8, 20, 99}, 'Y': {3, 4, 120, 4, 3}, 'Z': {97, 81, 73, 69, 67},
	'0': {62, 81, 73, 69, 62}, '1': {0, 66, 127, 64, 0}, '2': {98, 81, 73, 73, 70}, '3': {34, 65, 73, 73, 54}, '4': {24, 20, 18, 127, 16}, '5': {39, 69, 69, 69, 57}, '6': {60, 74, 73, 73, 48}, '7': {1, 113, 9, 5, 3}, '8': {54, 73, 73, 73, 54}, '9': {6, 73, 73, 41, 30}, '%': {99, 19, 8, 100, 99}, '/': {32, 16, 8, 4, 2}, '.': {0, 96, 96, 0, 0}, '-': {8, 8, 8, 8, 8}, ':': {0, 0, 36, 0, 0},
}

func frame(page int, value string, now time.Time) (b [1024]byte) {
	text := func(x, y, s int, str string) {
		for _, c := range str {
			for col, bits := range glyph[c] {
				for row := 0; row < 7; row++ {
					if bits&(1<<row) == 0 {
						continue
					}
					for dx := 0; dx < s; dx++ {
						for dy := 0; dy < s; dy++ {
							px, py := x+col*s+dx, y+row*s+dy
							if px < 128 && py < 64 {
								b[py/8*128+px] |= 1 << (py % 8)
							}
						}
					}
				}
			}
			x += 6 * s
		}
	}
	centered := func(y, s int, str string) {
		width := (6*len(str) - 1) * s
		text((128-width)/2, y, s, str)
	}
	text(2, 2, 1, "PI4")
	text(108, 2, 1, fmt.Sprintf("%d/%d", page+1, len(titles)))
	for i := 0; i < 128; i++ {
		b[128+i] |= 1 << 4
	}
	if page == clockPage {
		centered(2, 1, titles[page])
		centered(19, 4, now.Format("15:04"))
		centered(49, 2, clockDate(now))
		return
	}
	text(22, 2, 1, clockText(now))
	text(2, 17, 1, titles[page])
	scale := 2
	if len(value)*12 > 126 {
		scale = 1
	}
	text(2, 31, scale, value)
	text(2, 55, 1, "UP/DOWN  CENTER HOME")
	return
}

// Each byte holds eight vertical pixels. Reversing both the byte order
// and the bits maps (x, y) to (127-x, 63-y).
func rotate180(src [1024]byte) (dst [1024]byte) {
	for i, column := range src {
		dst[len(src)-1-i] = bits.Reverse8(column)
	}
	return dst
}
