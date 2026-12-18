//go:build darwin

package main

import (
	"syscall"
	"unsafe"
)

// termState is the saved terminal mode to restore later.
type termState struct{ t syscall.Termios }

func ioctl(fd, req uintptr, p unsafe.Pointer) error {
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, req, uintptr(p)); e != 0 {
		return e
	}
	return nil
}

// MakeRaw puts fd into raw mode (output post-processing stays on) and returns the old state.
func MakeRaw(fd int) (*termState, error) {
	var old syscall.Termios
	if err := ioctl(uintptr(fd), syscall.TIOCGETA, unsafe.Pointer(&old)); err != nil {
		return nil, err
	}
	raw := old
	raw.Iflag &^= syscall.IGNBRK | syscall.BRKINT | syscall.PARMRK | syscall.ISTRIP | syscall.INLCR | syscall.IGNCR | syscall.ICRNL | syscall.IXON
	raw.Lflag &^= syscall.ECHO | syscall.ECHONL | syscall.ICANON | syscall.ISIG | syscall.IEXTEN
	raw.Cflag &^= syscall.CSIZE | syscall.PARENB
	raw.Cflag |= syscall.CS8
	raw.Cc[syscall.VMIN] = 1
	raw.Cc[syscall.VTIME] = 0
	if err := ioctl(uintptr(fd), syscall.TIOCSETA, unsafe.Pointer(&raw)); err != nil {
		return nil, err
	}
	return &termState{old}, nil
}

// Restore puts the terminal back the way MakeRaw found it.
func Restore(fd int, s *termState) error {
	if s == nil {
		return nil
	}
	return ioctl(uintptr(fd), syscall.TIOCSETA, unsafe.Pointer(&s.t))
}

// GetSize returns the terminal size in columns and rows.
func GetSize(fd int) (cols, rows int, err error) {
	var ws struct{ Row, Col, X, Y uint16 }
	if err = ioctl(uintptr(fd), syscall.TIOCGWINSZ, unsafe.Pointer(&ws)); err != nil {
		return 0, 0, err
	}
	return int(ws.Col), int(ws.Row), nil
}
