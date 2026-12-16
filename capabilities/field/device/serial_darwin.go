package device

import "syscall"

const getTermios, setTermios = syscall.TIOCGETA, syscall.TIOCSETA

func configure(t *syscall.Termios, speed int) {
	t.Iflag, t.Oflag, t.Lflag = 0, 0, 0
	t.Cflag = syscall.CS8 | syscall.CREAD | syscall.CLOCAL
	t.Ispeed, t.Ospeed = uint64(speed), uint64(speed)
}
