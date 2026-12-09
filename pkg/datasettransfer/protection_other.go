//go:build !linux

package datasettransfer

import "os"

type authorityProtection struct{}

func (*authorityProtection) close()                              {}
func protectAuthority(path string) (*authorityProtection, error) { return nil, ErrDenied }

func (*authorityProtection) lockFile() (*os.File, error) { return nil, ErrDenied }

func (*authorityProtection) openRoot() (*os.Root, error) { return nil, ErrDenied }

func (*authorityProtection) policyMatches(digest [32]byte) bool { return false }
