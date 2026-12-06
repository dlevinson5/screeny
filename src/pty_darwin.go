package main

import (
	"os"
	"syscall"
)

// openPty returns a pty master and its slave (macOS: /dev/ptmx + TIOCPTYGRANT/UNLK/GNAME).
func openPty() (*os.File, *os.File, error) {
	m, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		return nil, nil, err
	}
	var name [128]byte
	if err := ioctl(m, syscall.TIOCPTYGRANT, nil); err == nil {
		err = ioctl(m, syscall.TIOCPTYUNLK, nil)
	}
	if err == nil {
		err = ioctl(m, syscall.TIOCPTYGNAME, &name)
	}
	if err != nil {
		m.Close()
		return nil, nil, err
	}
	n := 0
	for n < len(name) && name[n] != 0 {
		n++
	}
	s, err := os.OpenFile(string(name[:n]), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		m.Close()
		return nil, nil, err
	}
	return m, s, nil
}
