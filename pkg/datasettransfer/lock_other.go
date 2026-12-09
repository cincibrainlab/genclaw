//go:build !linux && !darwin

package datasettransfer

import "context"

func (authority *Authority) locked(operation func() error) error { return ErrDenied }

func (authority *Authority) lockedContext(ctx context.Context, operation func() error) error {
	return ErrDenied
}
