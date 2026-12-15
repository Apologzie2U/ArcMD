//go:build windows

package cli

import "golang.org/x/sys/windows"

type tuiTermState struct {
	inHandle  windows.Handle
	inMode    uint32
	outHandle windows.Handle
	outMode   uint32
	hasOut    bool
}

func tuiIsTerminal(fd uintptr) bool {
	var mode uint32
	return windows.GetConsoleMode(windows.Handle(fd), &mode) == nil
}

func tuiMakeRaw(inFD, outFD uintptr) (*tuiTermState, error) {
	inHandle := windows.Handle(inFD)
	var oldIn uint32
	if err := windows.GetConsoleMode(inHandle, &oldIn); err != nil {
		return nil, err
	}
	rawIn := oldIn
	rawIn &^= windows.ENABLE_ECHO_INPUT |
		windows.ENABLE_PROCESSED_INPUT |
		windows.ENABLE_LINE_INPUT |
		windows.ENABLE_WINDOW_INPUT |
		windows.ENABLE_MOUSE_INPUT
	rawIn |= windows.ENABLE_VIRTUAL_TERMINAL_INPUT
	if err := windows.SetConsoleMode(inHandle, rawIn); err != nil {
		// Fall back for legacy Windows consoles that reject VT input.
		rawIn &^= windows.ENABLE_VIRTUAL_TERMINAL_INPUT
		if err2 := windows.SetConsoleMode(inHandle, rawIn); err2 != nil {
			return nil, err2
		}
	}

	st := &tuiTermState{
		inHandle: inHandle,
		inMode:   oldIn,
	}
	outHandle := windows.Handle(outFD)
	var oldOut uint32
	if err := windows.GetConsoleMode(outHandle, &oldOut); err == nil {
		st.outHandle = outHandle
		st.outMode = oldOut
		st.hasOut = true
		vtOut := oldOut | windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING | windows.ENABLE_PROCESSED_OUTPUT
		_ = windows.SetConsoleMode(outHandle, vtOut)
	}
	return st, nil
}

func tuiRestoreTerm(state *tuiTermState) error {
	if state == nil {
		return nil
	}
	err := windows.SetConsoleMode(state.inHandle, state.inMode)
	if state.hasOut {
		if err2 := windows.SetConsoleMode(state.outHandle, state.outMode); err == nil {
			err = err2
		}
	}
	return err
}

func tuiTermSize(fd uintptr) (cols, rows int) {
	var info windows.ConsoleScreenBufferInfo
	if err := windows.GetConsoleScreenBufferInfo(windows.Handle(fd), &info); err == nil {
		c := int(info.Window.Right - info.Window.Left + 1)
		r := int(info.Window.Bottom - info.Window.Top + 1)
		if c > 0 && r > 0 {
			return c, r
		}
	}
	return 80, 24
}

func tuiInputReady(fd uintptr, timeoutMs int) bool {
	if timeoutMs < 0 {
		timeoutMs = 0
	}
	ev, err := windows.WaitForSingleObject(windows.Handle(fd), uint32(timeoutMs))
	return err == nil && ev == windows.WAIT_OBJECT_0
}
