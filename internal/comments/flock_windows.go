//go:build windows

package comments

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
	"unsafe"
)

var (
	modKernel32      = syscall.NewLazyDLL("kernel32.dll")
	procLockFileEx   = modKernel32.NewProc("LockFileEx")
	procUnlockFileEx = modKernel32.NewProc("UnlockFileEx")
)

const (
	lockfileFailImmediately = 0x00000001
	lockfileExclusiveLock   = 0x00000002
	lockAcquireTimeout      = 5 * time.Second
)

func acquireFileLock(lockPath string) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(lockAcquireTimeout)
	for {
		var ol syscall.Overlapped
		r1, _, callErr := procLockFileEx.Call(
			f.Fd(),
			lockfileExclusiveLock|lockfileFailImmediately,
			0,
			1,
			0,
			uintptr(unsafe.Pointer(&ol)),
		)
		if r1 != 0 {
			return func() {
				var uol syscall.Overlapped
				_, _, _ = procUnlockFileEx.Call(
					f.Fd(),
					0,
					1,
					0,
					uintptr(unsafe.Pointer(&uol)),
				)
				_ = f.Close()
			}, nil
		}
		if time.Now().After(deadline) {
			_ = f.Close()
			return nil, fmt.Errorf("comments: lock timeout on %s: %v", filepath.Base(lockPath), callErr)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
