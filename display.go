package main

import (
	"fmt"
	"hash/crc32"
	"math/bits"
	"strings"
	"time"
)

func checksum(b [1024]byte) uint32 { return crc32.ChecksumIEEE(b[:]) }

// Five vertical columns per glyph. Bit zero is the top pixel.
var glyph = map[rune][5]byte{
	'A': {126, 9, 9, 9, 126}, 'B': {127, 73, 73, 73, 54}, 'C': {62, 65, 65, 65, 34}, 'D': {127, 65, 65, 34, 28}, 'E': {127, 73, 73, 73, 65}, 'F': {127, 9, 9, 9, 1}, 'G': {62, 65, 73, 73, 122}, 'H': {127, 8, 8, 8, 127}, 'I': {0, 65, 127, 65, 0}, 'J': {32, 64, 65, 63, 1}, 'K': {127, 8, 20, 34, 65}, 'L': {127, 64, 64, 64, 64}, 'M': {127, 2, 12, 2, 127}, 'N': {127, 4, 8, 16, 127}, 'O': {62, 65, 65, 65, 62}, 'P': {127, 9, 9, 9, 6}, 'Q': {62, 65, 81, 33, 94}, 'R': {127, 9, 25, 41, 70}, 'S': {38, 73, 73, 73, 50}, 'T': {1, 1, 127, 1, 1}, 'U': {63, 64, 64, 64, 63}, 'V': {31, 32, 64, 32, 31}, 'W': {127, 32, 24, 32, 127}, 'X': {99, 20, 8, 20, 99}, 'Y': {3, 4, 120, 4, 3}, 'Z': {97, 81, 73, 69, 67},
	'0': {62, 81, 73, 69, 62}, '1': {0, 66, 127, 64, 0}, '2': {98, 81, 73, 73, 70}, '3': {34, 65, 73, 73, 54}, '4': {24, 20, 18, 127, 16}, '5': {39, 69, 69, 69, 57}, '6': {60, 74, 73, 73, 48}, '7': {1, 113, 9, 5, 3}, '8': {54, 73, 73, 73, 54}, '9': {6, 73, 73, 41, 30}, '%': {99, 19, 8, 100, 99}, '/': {32, 16, 8, 4, 2}, '.': {0, 96, 96, 0, 0}, '-': {8, 8, 8, 8, 8}, ':': {0, 0, 36, 0, 0},
	'!': {0, 0, 95, 0, 0}, '"': {0, 7, 0, 7, 0}, '#': {20, 127, 20, 127, 20},
	'$': {36, 42, 127, 42, 18}, '&': {54, 73, 86, 32, 80}, '\'': {0, 0, 7, 0, 0},
	'(': {0, 28, 34, 65, 0}, ')': {0, 65, 34, 28, 0}, '*': {20, 8, 62, 8, 20},
	'+': {8, 8, 62, 8, 8}, ',': {0, 64, 32, 0, 0}, ';': {0, 64, 36, 0, 0},
	'<': {8, 20, 34, 65, 0}, '=': {20, 20, 20, 20, 20}, '>': {0, 65, 34, 20, 8},
	'?': {2, 1, 81, 9, 6}, '@': {62, 65, 93, 85, 30}, '[': {0, 127, 65, 65, 0},
	'\\': {3, 4, 8, 16, 96}, ']': {0, 65, 65, 127, 0}, '^': {4, 2, 1, 2, 4},
	'_': {64, 64, 64, 64, 64}, '`': {0, 1, 2, 4, 0}, '{': {0, 8, 54, 65, 0},
	'|': {0, 0, 127, 0, 0}, '}': {0, 65, 54, 8, 0}, '~': {4, 2, 4, 8, 4},
}

func font(b *[1024]byte) func(int, int, int, string) {
	return func(x, y, s int, str string) {
		for _, c := range str {
			for col, bits := range glyph[c] {
				for row := 0; row < 7; row++ {
					if bits&(1<<row) == 0 {
						continue
					}
					for dx := 0; dx < s; dx++ {
						for dy := 0; dy < s; dy++ {
							px, py := x+col*s+dx, y+row*s+dy
							if px >= 0 && py >= 0 && px < 128 && py < 64 {
								b[py/8*128+px] |= 1 << (py % 8)
							}
						}
					}
				}
			}
			x += 6 * s
		}
	}
}

func frame(page int, value string, now time.Time) (b [1024]byte) {
	text := font(&b)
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

// Sample bitmap glyphs at the destination pixel centres for the intermediate
// headline size and the shorter footer. Draw only when presenting a notice.
func drawNoticeText(b *[1024]byte, x, y int, face noticeFace, str string) {
	for _, c := range str {
		g := glyph[c]
		for dx := range face.width {
			col := g[(2*dx+1)*5/(2*face.width)]
			if col == 0 {
				continue
			}
			for dy := range face.height {
				row := (2*dy+1)*7 / (2 * face.height)
				if col&(1<<row) != 0 {
					py := y + dy
					b[py/8*128+x+dx] |= 1 << (py % 8)
				}
			}
		}
		x += face.width + face.gap
	}
}

func overlayFrame(c *controls) (b [1024]byte, description string) {
	if c.flashPhase != 0 {
		if c.flashPhase%2 == 1 {
			// Blink a 2-pixel border, not the entire panel.
			for x := range 128 {
				b[x], b[7*128+x] = 0x03, 0xc0
			}
			for page := range 8 {
				row := b[page*128 : (page+1)*128]
				row[0], row[1], row[126], row[127] = 0xff, 0xff, 0xff, 0xff
			}
			return b, "ALERT FLASH ON"
		}
		return b, "ALERT FLASH OFF"
	}
	text := font(&b)
	if c.notice != nil {
		face := c.notice.face
		draw := func(y int, face noticeFace, line string) {
			x := 2
			if len(c.notice.lines) == 1 {
				x = (128 - face.textWidth(len(line))) / 2
			}
			drawNoticeText(&b, x, y, face, line)
		}
		height := face.blockHeight(len(c.notice.lines))
		bodyHeight := noticeBodyHeight
		description := "NOTIFICATION | " + strings.Join(c.notice.lines, " ")
		if footer := c.notice.footer; footer != "" {
			bodyHeight = bodyWithFooter
			draw(footerY, footerFace, footer)
			description += " | " + footer
		}
		y := (bodyHeight - height) / 2
		for _, line := range c.notice.lines {
			draw(y, face, line)
			y += face.height + face.lineGap
		}
		page, bar := countdownPage(countdownPixels, 0)
		copy(b[128*page:], bar[:])
		return b, description
	}
	for x := 0; x < 128; x++ {
		b[128+x] |= 1 << 4
	}
	text(2, 2, 1, "NOTIFY SETTINGS")
	seconds := c.durationSeconds()
	text(2, 18, 1, "DISPLAY TIME")
	text(98, 17, 1, fmt.Sprintf("%2d S", seconds))
	filled := (seconds - minNotificationSeconds) * 117 / (maxNotificationSeconds - minNotificationSeconds)
	for x := 4; x <= 123; x++ {
		b[4*128+x] |= 1<<2 | 1<<7
		if x == 4 || x == 123 || x-5 < filled {
			b[4*128+x] |= 0x78
		}
	}
	text(2, 55, 1, "LEFT/RIGHT   OK BACK")
	return b, fmt.Sprintf("NOTIFY SETTINGS | %d S", seconds)
}

const countdownPixels = 124

func (c *controls) countdownWidth(now time.Time) int {
	if c.noticeDeadline.IsZero() {
		return countdownPixels
	}
	left := c.noticeDeadline.Sub(now)
	duration := time.Duration(c.durationSeconds()) * time.Second
	return int(min(countdownPixels, (max(0, left)*countdownPixels+duration-1)/duration))
}

// Logical rows 62–63 occupy one SH1106 page, also after a 180° rotation.
func countdownPage(width, rotation int) (page int, b [128]byte) {
	for i := 2; i < 2+width; i++ {
		if rotation == 180 {
			b[127-i] = 0x03
		} else {
			b[i] = 0xc0
		}
	}
	if rotation == 180 {
		return 0, b
	}
	return 7, b
}

// Each byte holds eight vertical pixels. Reversing both the byte order
// and the bits maps (x, y) to (127-x, 63-y).
func rotate180(src [1024]byte) (dst [1024]byte) {
	for i, column := range src {
		dst[len(src)-1-i] = bits.Reverse8(column)
	}
	return dst
}
