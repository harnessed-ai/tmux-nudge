package collect

import (
	"errors"
	"syscall"
)

// ProcessAlive reports whether pid exists (EPERM still means it exists).
func ProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}
