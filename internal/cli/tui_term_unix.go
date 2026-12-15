//go:build !windows

package cli

import (
	"errors"
	"runtime"

	"golang.org/x/sys/unix"
)

type tuiTermState struct {
	fd      int
	setReq  uint
	termios unix.Termios
}

func termiosIoctls() (getReq, setReq uint, ok bool) {
	switch runtime.GOOS {
	case "linux":
		return 0x5401, 0x5402, true // TCGETS, TCSETS
	case "darwin":
		return 0x40487413, 0x80487414, true // TIOCGETA, TIOCSETA
	case "freebsd", "openbsd", "netbsd", "dragonfly":
		return 0x402c7413, 0x802c7414, true // TIOCGETA, TIOCSETA
	default:
		return 0, 0, false
	}
}

func tuiIsTerminal(fd uintptr) bool {
	getReq, _, ok := termiosIoctls()
	if !ok {
		return false
	}
	_, err := unix.IoctlGetTermios(int(fd), getReq)
	return err == nil
}

func tuiMakeRaw(inFD, _ uintptr) (*tuiTermState, error) {
	getReq, setReq, ok := termiosIoctls()
	if !ok {
		return nil, errors.New("raw terminal unsupported on " + runtime.GOOS)
	}
	fd := int(inFD)
	oldState, err := unix.IoctlGetTermios(fd, getReq)
	if err != nil {
		return nil, err
	}
	raw := *oldState
	raw.Iflag &^= unix.IGNBRK | unix.BRKINT | unix.PARMRK | unix.ISTRIP |
		unix.INLCR | unix.IGNCR | unix.ICRNL | unix.IXON
	raw.Lflag &^= unix.ECHO | unix.ECHONL | unix.ICANON | unix.ISIG | unix.IEXTEN
	raw.Cflag &^= unix.CSIZE | unix.PARENB
	raw.Cflag |= unix.CS8
	raw.Cc[unix.VMIN] = 1
	raw.Cc[unix.VTIME] = 0
	if err := unix.IoctlSetTermios(fd, setReq, &raw); err != nil {
		return nil, err
	}
	return &tuiTermState{
		fd:      fd,
		setReq:  setReq,
		termios: *oldState,
	}, nil
}

func tuiRestoreTerm(state *tuiTermState) error {
	if state == nil {
		return nil
	}
	return unix.IoctlSetTermios(state.fd, state.setReq, &state.termios)
}

func tuiTermSize(fd uintptr) (cols, rows int) {
	ws, err := unix.IoctlGetWinsize(int(fd), unix.TIOCGWINSZ)
	if err == nil && ws.Col > 0 && ws.Row > 0 {
		return int(ws.Col), int(ws.Row)
	}
	return 80, 24
}

func tuiInputReady(fd uintptr, timeoutMs int) bool {
	fds := []unix.PollFd{{
		Fd:     int32(fd),
		Events: unix.POLLIN,
	}}
	for {
		n, err := unix.Poll(fds, timeoutMs)
		if err == unix.EINTR {
			continue
		}
		return err == nil && n > 0 && (fds[0].Revents&unix.POLLIN) != 0
	}
}
