//go:build linux

package datasettransfer

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"golang.org/x/sys/unix"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestMain(main *testing.M) {
	if os.Getenv("DATASET_PROTECTED_FIXTURE") == "1" && os.Geteuid() == 0 {
		if err := setupProtectedFixture(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		child := exec.Command(os.Args[0], "-test.run=^TestOtherUIDDenied$")
		child.Env = append(os.Environ(), "DATASET_OTHER_UID=1")
		child.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: 10002, Gid: 10002, NoSetGroups: true}}
		if output, err := child.CombinedOutput(); err != nil {
			fmt.Fprintln(os.Stderr, string(output))
			os.Exit(2)
		}
		if err := unix.Setgroups(nil); err != nil {
			panic(err)
		}
		if err := unix.Setgid(10001); err != nil {
			panic(err)
		}
		if err := unix.Setuid(10001); err != nil {
			panic(err)
		}
		var capabilities [2]unix.CapUserData
		header := unix.CapUserHeader{Version: unix.LINUX_CAPABILITY_VERSION_3}
		if err := unix.Capset(&header, &capabilities[0]); err != nil {
			panic(err)
		}
		if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
			panic(err)
		}
	}
	os.Exit(main.Run())
}
func setupProtectedFixture() error {
	if err := os.Mkdir("/fixture", 0755); err != nil && !os.IsExist(err) {
		return err
	}
	fixture, err := os.Lstat("/fixture")
	if err != nil {
		return err
	}
	metadata, ok := fixture.Sys().(*syscall.Stat_t)
	if !fixture.IsDir() || fixture.Mode().Perm() != 0755 || !ok || metadata.Uid != 0 || metadata.Gid != 0 {
		return fmt.Errorf("fixture root must be a root-owned 0755 directory")
	}
	if err := os.Mkdir("/fixture/storage", 0755); err != nil {
		return err
	}
	for _, name := range []string{"grants", "policy", "cancel", "process", "revocation", "expiry", "binding", "conflict", "canonical-lock", "canonical-policy", "constructor", "crash"} {
		ceiling, reserve := int64(4096), int64(512)
		catalog := map[string]CatalogEntry{"fixture": {Version: "v1", SourceURL: "https://example.org/data", Destination: "dataset.bin", MaxBytes: 1024, Inactivity: time.Second, Overall: time.Minute}}
		if name == "policy" {
			ceiling, reserve = 100, 10
			catalog = map[string]CatalogEntry{"data": {Version: "v1", SourceURL: "https://example.org/data", Destination: "data", MaxBytes: 10, Inactivity: time.Second, Overall: time.Minute}}
		}
		if name == "cancel" {
			ceiling, reserve = 100, 10
			catalog = map[string]CatalogEntry{}
		}
		path := "/fixture/" + name
		if err := os.Mkdir(path, 0700); err != nil {
			return err
		}
		if err := os.Chown(path, 10001, 10001); err != nil {
			return err
		}
		policy, _ := json.Marshal(struct {
			Catalog          map[string]CatalogEntry
			Ceiling, Reserve int64
		}{catalog, ceiling, reserve})
		digest := sha256.Sum256(policy)
		if err := os.WriteFile(path+"/policy", digest[:], 0600); err != nil {
			return err
		}
		if err := os.Chown(path+"/policy", 10001, 10001); err != nil {
			return err
		}
		if err := os.WriteFile(path+".lock", nil, 0444); err != nil {
			return err
		}
		storagePath := "/fixture/storage/" + name
		if name == "conflict" {
			storagePath = "/fixture/storage/binding"
		} else if err := os.Mkdir(storagePath, 0755); err != nil {
			return err
		}
		var storage unix.Stat_t
		if err := unix.Stat(storagePath, &storage); err != nil {
			return err
		}
		binding, _ := json.Marshal(volumeBinding{StoragePath: storagePath, ProvisioningID: "fixture-20261207", Device: uint64(storage.Dev), Inode: storage.Ino})
		if err := os.WriteFile(path+".binding", binding, 0444); err != nil {
			return err
		}
		if name != "conflict" {
			var journal, lock unix.Stat_t
			if err := unix.Stat(path, &journal); err != nil {
				return err
			}
			if err := unix.Stat(path+".lock", &lock); err != nil {
				return err
			}
			canonical := storageAuthority{ProvisioningID: "fixture-20261207", JournalDevice: uint64(journal.Dev), JournalInode: journal.Ino, LockDevice: uint64(lock.Dev), LockInode: lock.Ino, PolicyDigest: digest}
			if name == "canonical-lock" {
				canonical.LockInode++
			}
			if name == "canonical-policy" {
				canonical.PolicyDigest[0] ^= 1
			}
			record, err := json.Marshal(canonical)
			if err != nil {
				return err
			}
			if err := os.WriteFile(storagePath+"/.dataset-transfer-authority", record, 0444); err != nil {
				return err
			}
		}
		if name == "crash" {
			grant, err := json.Marshal(Grant{Entry: catalog["fixture"], State: "claimed"})
			if err != nil {
				return err
			}
			grantPath := path + "/" + strings.Repeat("c", 64) + ".json"
			if err := os.WriteFile(grantPath, grant, 0600); err != nil {
				return err
			}
			if err := os.Chown(grantPath, 10001, 10001); err != nil {
				return err
			}
			file, err := os.Open(grantPath)
			if err != nil {
				return err
			}
			err = file.Sync()
			file.Close()
			if err != nil {
				return err
			}
		}
		for _, filePath := range []string{path + "/policy", path + ".lock", path + ".binding", path, storagePath + "/.dataset-transfer-authority", storagePath, "/fixture/storage", "/fixture"} {
			file, err := os.Open(filePath)
			if err != nil {
				return err
			}
			err = file.Sync()
			file.Close()
			if err != nil {
				return err
			}
		}
	}
	parent, err := os.Open("/")
	if err != nil {
		return err
	}
	defer parent.Close()
	return parent.Sync()
}
func provisionFixture(t *testing.T, name string, catalog map[string]CatalogEntry, ceiling, reserve int64) string {
	t.Helper()
	requireProtectedFixture(t)
	return "/fixture/" + name
}
