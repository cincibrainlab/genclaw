//go:build linux

package datasettransfer

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

type authorityProtection struct {
	lockName    string
	storage     int
	binding     volumeBinding
	bindingName string
	directories []int
	lock        int
	lockStat    unix.Stat_t
	canonical   storageAuthority
}

func (protection *authorityProtection) close() {
	for _, descriptor := range protection.directories {
		unix.Close(descriptor)
	}
	unix.Close(protection.lock)
	unix.Close(protection.storage)
}
func protectAuthority(path string) (*authorityProtection, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || os.Geteuid() == 0 {
		return nil, ErrDenied
	}
	protection := &authorityProtection{lock: -1, storage: -1}
	failed := true
	defer func() {
		if failed {
			protection.close()
		}
	}()
	current, err := unix.Open("/", unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, ErrDenied
	}
	protection.directories = append(protection.directories, current)
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	for index, part := range parts {
		var parent unix.Stat_t
		if unix.Fstat(current, &parent) != nil || parent.Uid != 0 || parent.Mode&0022 != 0 {
			return nil, ErrDenied
		}
		next, err := unix.Openat2(current, part, &unix.OpenHow{Flags: unix.O_PATH | unix.O_DIRECTORY | unix.O_CLOEXEC, Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS})
		if err != nil {
			return nil, ErrDenied
		}
		protection.directories = append(protection.directories, next)
		current = next
		if index == len(parts)-1 {
			var journal unix.Stat_t
			if unix.Fstat(current, &journal) != nil || journal.Uid != uint32(os.Geteuid()) || journal.Mode&0777 != 0700 {
				return nil, ErrDenied
			}
		}
	}
	// The lock lives in the root-owned non-writable parent, never the mutable journal.
	parent := protection.directories[len(protection.directories)-2]
	lock, err := unix.Openat2(parent, filepath.Base(path)+".lock", &unix.OpenHow{Flags: unix.O_RDONLY | unix.O_CLOEXEC, Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS})
	if err != nil {
		return nil, ErrDenied
	}
	protection.lock = lock
	protection.lockName = filepath.Base(path) + ".lock"
	if unix.Fstat(lock, &protection.lockStat) != nil || protection.lockStat.Uid != 0 || protection.lockStat.Mode&0022 != 0 || protection.lockStat.Mode&unix.S_IFMT != unix.S_IFREG || protection.lockStat.Nlink != 1 {
		return nil, ErrDenied
	}
	protection.bindingName = filepath.Base(path) + ".binding"
	if readProtectedJSON(parent, protection.bindingName, &protection.binding) != nil || protection.binding.ProvisioningID == "" {
		return nil, ErrDenied
	}
	storagePath := protection.binding.StoragePath
	if !filepath.IsAbs(storagePath) || filepath.Clean(storagePath) != storagePath {
		return nil, ErrDenied
	}
	ancestor := protection.directories[0]
	var storageAncestors []int
	defer func() {
		for _, descriptor := range storageAncestors {
			unix.Close(descriptor)
		}
	}()
	components := strings.Split(strings.TrimPrefix(storagePath, "/"), "/")
	for _, component := range components[:len(components)-1] {
		next, err := unix.Openat2(ancestor, component, &unix.OpenHow{Flags: unix.O_PATH | unix.O_DIRECTORY | unix.O_CLOEXEC, Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS})
		if err != nil {
			return nil, ErrDenied
		}
		storageAncestors = append(storageAncestors, next)
		var metadata unix.Stat_t
		if unix.Fstat(next, &metadata) != nil || metadata.Uid != 0 || metadata.Mode&0022 != 0 {
			return nil, ErrDenied
		}
		ancestor = next
	}
	storage, err := unix.Openat2(protection.directories[0], strings.TrimPrefix(storagePath, "/"), &unix.OpenHow{Flags: unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC, Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS})
	if err != nil {
		return nil, ErrDenied
	}
	protection.storage = storage
	var storageStat unix.Stat_t
	if unix.Fstat(storage, &storageStat) != nil || uint64(storageStat.Dev) != protection.binding.Device || storageStat.Ino != protection.binding.Inode || storageStat.Uid != 0 || storageStat.Mode&0022 != 0 {
		return nil, ErrDenied
	}
	var journal unix.Stat_t
	if unix.Fstat(current, &journal) != nil || readProtectedJSON(storage, ".dataset-transfer-authority", &protection.canonical) != nil || protection.canonical.ProvisioningID != protection.binding.ProvisioningID || protection.canonical.JournalDevice != uint64(journal.Dev) || protection.canonical.JournalInode != journal.Ino || protection.canonical.LockDevice != uint64(protection.lockStat.Dev) || protection.canonical.LockInode != protection.lockStat.Ino {
		return nil, ErrDenied
	}
	failed = false
	return protection, nil
}

func (protection *authorityProtection) lockFile() (*os.File, error) {
	if protection == nil {
		return nil, ErrDenied
	}
	parent := protection.directories[len(protection.directories)-2]
	var current unix.Stat_t
	if unix.Fstatat(parent, protection.lockName, &current, unix.AT_SYMLINK_NOFOLLOW) != nil || current.Dev != protection.lockStat.Dev || current.Ino != protection.lockStat.Ino || current.Uid != 0 || current.Mode&0022 != 0 {
		return nil, ErrDenied
	}
	var binding volumeBinding
	var storage unix.Stat_t
	var canonical storageAuthority
	if readProtectedJSON(parent, protection.bindingName, &binding) != nil || binding != protection.binding || unix.Fstat(protection.storage, &storage) != nil || uint64(storage.Dev) != binding.Device || storage.Ino != binding.Inode || readProtectedJSON(protection.storage, ".dataset-transfer-authority", &canonical) != nil || canonical != protection.canonical {
		return nil, ErrDenied
	}
	descriptor, err := unix.Dup(protection.lock)
	if err != nil {
		return nil, ErrDenied
	}
	return os.NewFile(uintptr(descriptor), "authority-lock"), nil
}

func readProtectedJSON(directory int, name string, value any) error {
	descriptor, err := unix.Openat2(directory, name, &unix.OpenHow{Flags: unix.O_RDONLY | unix.O_CLOEXEC | unix.O_NONBLOCK, Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS})
	if err != nil {
		return ErrDenied
	}
	file := os.NewFile(uintptr(descriptor), name)
	defer file.Close()
	var metadata unix.Stat_t
	if unix.Fstat(descriptor, &metadata) != nil || metadata.Uid != 0 || metadata.Mode&0022 != 0 || metadata.Mode&unix.S_IFMT != unix.S_IFREG || metadata.Nlink != 1 {
		return ErrDenied
	}
	raw, err := io.ReadAll(io.LimitReader(file, 4097))
	if err != nil || len(raw) > 4096 || json.Unmarshal(raw, value) != nil {
		return ErrDenied
	}
	return nil
}

type storageAuthority struct {
	ProvisioningID string
	JournalDevice  uint64
	JournalInode   uint64
	LockDevice     uint64
	LockInode      uint64
	PolicyDigest   [32]byte
}

func (protection *authorityProtection) policyMatches(digest [32]byte) bool {
	return protection.canonical.PolicyDigest == digest
}

type volumeBinding struct {
	StoragePath    string
	ProvisioningID string
	Device         uint64
	Inode          uint64
}

func (protection *authorityProtection) openRoot() (*os.Root, error) {
	descriptor := protection.directories[len(protection.directories)-1]
	return os.OpenRoot(fmt.Sprintf("/proc/self/fd/%d", descriptor))
}
