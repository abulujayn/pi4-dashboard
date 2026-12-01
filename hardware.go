package main

import (
	"fmt"
	"io"
	"os"
	"syscall"
	"time"
	"unsafe"
)

// Linux gpiohandle_request and gpiohandle_data from linux/gpio.h.
type handleRequest struct {
	Offsets  [64]uint32
	Flags    uint32
	Defaults [64]byte
	Consumer [32]byte
	Lines    uint32
	FD       int32
}

func ioctl(f *os.File, op uintptr, arg unsafe.Pointer) error {
	_, _, e := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), op, uintptr(arg))
	if e != 0 {
		return fmt.Errorf("%s ioctl %#x: %w", f.Name(), op, e)
	}
	return nil
}
func lines(chip *os.File, pins []uint32, flags uint32, defaults []byte) (*os.File, error) {
	var r handleRequest
	copy(r.Offsets[:], pins)
	copy(r.Consumer[:], "pi4-panel")
	copy(r.Defaults[:], defaults)
	r.Flags = flags
	r.Lines = uint32(len(pins))
	if e := ioctl(chip, 0xc16cb403, unsafe.Pointer(&r)); e != nil {
		return nil, e
	}
	return os.NewFile(uintptr(r.FD), "GPIO lines"), nil
}

type panel struct{ spi, out, in *os.File }

func (p *panel) close() {
	if p.out != nil && p.spi != nil {
		_ = p.send(false, []byte{0xae})
	}
	for _, f := range []*os.File{p.in, p.out, p.spi} {
		if f != nil {
			f.Close()
		}
	}
}
func (p *panel) set(dc, rst byte) error {
	v := [64]byte{dc, rst}
	return ioctl(p.out, 0xc040b409, unsafe.Pointer(&v))
}
func (p *panel) send(data bool, buf []byte) error {
	var dc byte
	if data {
		dc = 1
	}
	if e := p.set(dc, 1); e != nil {
		return e
	}
	n, e := p.spi.Write(buf)
	if e == nil && n != len(buf) {
		return io.ErrShortWrite
	}
	return e
}
func openPanel(spiPath, chipPath string) (p *panel, err error) {
	h := new(panel)
	defer func() {
		if err != nil {
			h.close()
		}
	}()
	h.spi, err = os.OpenFile(spiPath, os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	var mode byte
	bits := byte(8)
	hz := uint32(1000000)
	for _, cfg := range []struct {
		op  uintptr
		ptr unsafe.Pointer
	}{{0x40016b01, unsafe.Pointer(&mode)}, {0x40016b03, unsafe.Pointer(&bits)}, {0x40046b04, unsafe.Pointer(&hz)}} {
		if e := ioctl(h.spi, cfg.op, cfg.ptr); e != nil {
			return nil, e
		}
	}
	chip, e := os.Open(chipPath)
	if e != nil {
		return nil, e
	}
	defer chip.Close()
	// Request all inputs with pull-ups. Electrical low means pressed.
	h.in, e = lines(chip, []uint32{6, 19, 5, 26, 13, 21, 20, 16}, 1|32, nil)
	if e != nil {
		return nil, e
	}
	h.out, e = lines(chip, []uint32{24, 25}, 2, []byte{0, 1})
	if e != nil {
		return nil, e
	}
	if e = h.set(0, 0); e != nil {
		return nil, e
	}
	time.Sleep(20 * time.Millisecond)
	if e = h.set(0, 1); e != nil {
		return nil, e
	}
	time.Sleep(20 * time.Millisecond)
	init := []byte{0xae, 0xd5, 0x80, 0xa8, 0x3f, 0xd3, 0, 0x40, 0xad, 0x8b, 0xa1, 0xc8, 0xda, 0x12, 0x81, 0x60, 0xd9, 0x22, 0xdb, 0x35, 0xa4, 0xa6}
	if e = h.send(false, init); e != nil {
		return nil, e
	}
	if e = h.display([1024]byte{}); e != nil {
		return nil, e
	}
	if e = h.send(false, []byte{0xaf}); e != nil {
		return nil, e
	}
	return h, nil
}
func (p *panel) displayPage(page int, data []byte) error {
	if e := p.send(false, []byte{0xb0 + byte(page), 2, 0x10}); e != nil {
		return e
	}
	return p.send(true, data)
}
func (p *panel) display(buf [1024]byte) error {
	for page := 0; page < 8; page++ {
		if e := p.displayPage(page, buf[128*page:128*(page+1)]); e != nil {
			return e
		}
	}
	return nil
}
func (p *panel) buttons() (byte, error) {
	var raw [64]byte
	if e := ioctl(p.in, 0xc040b408, unsafe.Pointer(&raw)); e != nil {
		return 0, e
	}
	var mask byte
	for i := range keys {
		if raw[i] == 0 {
			mask |= 1 << i
		}
	}
	return mask, nil
}
