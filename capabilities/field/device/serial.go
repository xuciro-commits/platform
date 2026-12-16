//go:build darwin || linux

package device

import (
	"errors"
	"os"
	"strings"
	"syscall"
	"unsafe"
)

// The port is a dedicated 8N1 channel. Use nonblocking open so the Go poller
// can interrupt a missing response at the operation deadline.
func openSerial(path string, baud int) (Port, error) {
	speed, ok := map[int]int{9600: syscall.B9600, 19200: syscall.B19200, 38400: syscall.B38400, 57600: syscall.B57600, 115200: syscall.B115200}[baud]
	if !strings.HasPrefix(path, "/dev/") || !ok {
		return nil, errors.New("expected /dev/ path and supported baud rate")
	}
	f, err := os.OpenFile(path, os.O_RDWR|syscall.O_NONBLOCK|syscall.O_NOCTTY, 0)
	if err != nil {
		return nil, err
	}
	var cfg syscall.Termios
	raw, err := f.SyscallConn()
	if err != nil {
		f.Close()
		return nil, err
	}
	var code syscall.Errno
	err = raw.Control(func(fd uintptr) {
		_, _, code = syscall.Syscall(syscall.SYS_IOCTL, fd, getTermios, uintptr(unsafe.Pointer(&cfg)))
		if code != 0 {
			return
		}
		configure(&cfg, speed)
		cfg.Cc[syscall.VMIN], cfg.Cc[syscall.VTIME] = 1, 0
		_, _, code = syscall.Syscall(syscall.SYS_IOCTL, fd, setTermios, uintptr(unsafe.Pointer(&cfg)))
	})
	if err != nil || code != 0 {
		f.Close()
		if err != nil {
			return nil, err
		}
		return nil, code
	}
	return f, nil
}
