package main

import (
	"fmt"
	"os"
	"syscall"
)

// openPty returns a pty master and its slave (Linux: /dev/ptmx + TIOCGPTN/TIOCSPTLCK).
func openPty() (*os.File, *os.File, error) {
	m, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		return nil, nil, err
	}
	var n, unlock uint32
	if err := ioctl(m, syscall.TIOCGPTN, &n); err != nil {
		m.Close()
		return nil, nil, err
	}
	if err := ioctl(m, syscall.TIOCSPTLCK, &unlock); err != nil {
		m.Close()
		return nil, nil, err
	}
	s, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		m.Close()
		return nil, nil, err
	}
	return m, s, nil
}
