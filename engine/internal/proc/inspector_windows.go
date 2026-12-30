//go:build windows

package proc

import (
	"context"
	"errors"
	"math"

	"golang.org/x/sys/windows"
)

// The Job handle was private to the old host. Never signal a process by
// persisted PID. A live PID, including possible reuse, keeps the lock held.
func inspectTree(_ context.Context, scope processScope) bool {
	if scope.PID < 2 || int64(scope.PID) > math.MaxUint32 {
		return false
	}
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(scope.PID))
	if err != nil {
		return errors.Is(err, windows.ERROR_INVALID_PARAMETER)
	}
	defer func() { _ = windows.CloseHandle(h) }()
	state, err := windows.WaitForSingleObject(h, 0)
	return err == nil && state == windows.WAIT_OBJECT_0
}

func processIdentity(int) string { return "" }
