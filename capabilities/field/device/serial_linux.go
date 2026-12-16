package device

import "syscall"

const getTermios, setTermios = syscall.TCGETS, syscall.TCSETS

func configure(t *syscall.Termios, speed int) {
	t.Iflag, t.Oflag, t.Lflag = 0, 0, 0
	t.Cflag = uint32(speed) | syscall.CS8 | syscall.CREAD | syscall.CLOCAL
}
