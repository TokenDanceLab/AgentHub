//go:build unix

package proc

import (
	"context"
	"errors"
	"math"
	"syscall"
)

// A persisted PGID alone is never authority to kill a possibly recycled
// group. With an absent leader and surviving members keep the lock held.
func inspectTree(ctx context.Context, scope processScope) bool {
	if scope.PGID > math.MaxInt32 || scope.PGID == syscall.Getpgrp() {
		return false
	}
	err := syscall.Kill(-scope.PGID, 0)
	if errors.Is(err, syscall.ESRCH) {
		return true
	}
	if err != nil || scope.Identity == "" || scope.Identity != processIdentity(scope.PID) || ctx.Err() != nil {
		return false
	}
	tree := processTree{pgid: scope.PGID}
	ctx, cancel := context.WithTimeout(ctx, drainBudget)
	defer cancel()
	if tree.terminate() != nil {
		return false
	}
	grace, stop := context.WithTimeout(ctx, defaultGrace)
	defer stop()
	if tree.waitEmpty(grace) == nil {
		return true
	}
	if ctx.Err() != nil || tree.kill() != nil {
		return false
	}
	return tree.waitEmpty(ctx) == nil
}
