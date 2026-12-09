//go:build linux || darwin

package datasettransfer

import (
	"bytes"
	"context"
	"golang.org/x/sys/unix"

	"time"
)

func (authority *Authority) locked(operation func() error) error {
	return authority.lockedContext(context.Background(), operation)
}

func (authority *Authority) lockedContext(ctx context.Context, operation func() error) error {
	for !authority.operation.TryLock() {
		select {
		case <-ctx.Done():
			return ErrDenied
		case <-time.After(5 * time.Millisecond):
		}
	}
	defer authority.operation.Unlock()
	file, err := authority.protection.lockFile()
	if err != nil {
		return ErrDenied
	}
	defer file.Close()
	for {
		if ctx.Err() != nil {
			return ErrDenied
		}
		err = unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB)
		if err == nil {
			break
		}
		if err != unix.EWOULDBLOCK && err != unix.EAGAIN {
			return ErrDenied
		}
		select {
		case <-ctx.Done():
			return ErrDenied
		case <-time.After(5 * time.Millisecond):
		}
	}
	defer unix.Flock(int(file.Fd()), unix.LOCK_UN)
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0022 != 0 {
		return ErrDenied
	}
	if len(authority.policyDigest) > 0 {
		policy, err := authority.root.ReadFile("policy")
		if err != nil || !bytes.Equal(policy, authority.policyDigest) {
			return ErrDenied
		}
	}
	return operation()
}
