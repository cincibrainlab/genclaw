//go:build linux

package datasettransfer

import (
	"context"
	"errors"
	"github.com/sipeed/picoclaw/pkg/workspaceaccess"
	"golang.org/x/sys/unix"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestIndependentClaimProcess(t *testing.T) {
	if os.Getenv("DATASET_CLAIM_CHILD") == "1" {
		authority, err := NewAuthority("/fixture/process", new(workspaceaccess.Gate), fixtureCatalog(), 4096, 512)
		if err != nil {
			os.Exit(3)
		}
		defer authority.Close()
		err = authority.locked(func() error {
			grant, err := authority.read(strings.Repeat("b", 64))
			if err != nil || grant.State != "issued" {
				return ErrDenied
			}
			grant.State = "claimed"
			return authority.write(strings.Repeat("b", 64), grant, false)
		})
		if err != nil {
			os.Exit(4)
		}
		os.Exit(0)
	}
	requireProtectedFixture(t)
	authority, err := NewAuthority("/fixture/process", new(workspaceaccess.Gate), fixtureCatalog(), 4096, 512)
	if err != nil {
		t.Fatal(err)
	}
	defer authority.Close()
	if err := authority.locked(func() error {
		return authority.write(strings.Repeat("b", 64), Grant{Entry: fixtureCatalog()["fixture"], State: "issued"}, true)
	}); err != nil {
		t.Fatal(err)
	}
	commands := make([]*exec.Cmd, 2)
	for index := range commands {
		commands[index] = exec.Command(os.Args[0], "-test.run=^TestIndependentClaimProcess$")
		commands[index].Env = append(os.Environ(), "DATASET_CLAIM_CHILD=1")
		if err := commands[index].Start(); err != nil {
			t.Fatal(err)
		}
	}
	winners := 0
	for _, command := range commands {
		if command.Wait() == nil {
			winners++
		}
	}
	if winners != 1 {
		t.Fatalf("independent claim winners: %d", winners)
	}
	reopened, err := NewAuthority("/fixture/process", new(workspaceaccess.Gate), fixtureCatalog(), 4096, 512)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	charged, err := reopened.charged()
	if err != nil || charged != 1024 {
		t.Fatalf("restart lost charge %d %v", charged, err)
	}
}
func fixtureCatalog() map[string]CatalogEntry {
	return map[string]CatalogEntry{"fixture": {Version: "v1", SourceURL: "https://example.org/data", Destination: "dataset.bin", MaxBytes: 1024, Inactivity: time.Second, Overall: time.Minute}}
}
func TestProtectedLockAndCapabilities(t *testing.T) {
	requireProtectedFixture(t)
	var data [2]unix.CapUserData
	header := unix.CapUserHeader{Version: unix.LINUX_CAPABILITY_VERSION_3}
	if unix.Capget(&header, &data[0]) != nil || data[0].Effective != 0 || data[1].Effective != 0 {
		t.Fatal("effective capabilities remain")
	}
	if os.Geteuid() != 10001 {
		t.Fatal("authority identity")
	}
	if err := os.Rename("/fixture/binding.lock", "/fixture/replaced"); err == nil {
		t.Fatal("authority can replace lock")
	}
	authority, err := NewAuthority("/fixture/binding", new(workspaceaccess.Gate), fixtureCatalog(), 4096, 512)
	if err != nil {
		t.Fatal(err)
	}
	defer authority.Close()
	authority.protection.lockStat.Ino++
	if err := authority.lockedContext(context.Background(), func() error { t.Fatal("replaced inode admitted"); return nil }); err == nil {
		t.Fatal("inode mismatch")
	}
}

func TestProtectedPathAndBindingDenials(t *testing.T) {
	requireProtectedFixture(t)
	directory := t.TempDir()
	if _, err := NewAuthority(directory, new(workspaceaccess.Gate), nil, 100, 10); err == nil {
		t.Fatal("writable ancestry accepted")
	}
	link := directory + "-link"
	if err := os.Symlink("/fixture/binding", link); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(link)
	if _, err := NewAuthority(link, new(workspaceaccess.Gate), fixtureCatalog(), 4096, 512); err == nil {
		t.Fatal("symlink accepted")
	}
	authority, err := NewAuthority("/fixture/binding", new(workspaceaccess.Gate), fixtureCatalog(), 4096, 512)
	if err != nil {
		t.Fatal(err)
	}
	defer authority.Close()
	authority.protection.binding.ProvisioningID = "different"
	if err := authority.locked(func() error { t.Fatal("changed provisioning accepted"); return nil }); err == nil {
		t.Fatal("binding mismatch")
	}
}

func TestCanonicalStorageAuthority(test *testing.T) {
	requireProtectedFixture(test)
	authority, err := NewAuthority("/fixture/binding", new(workspaceaccess.Gate), fixtureCatalog(), 4096, 512)
	if err != nil {
		test.Fatal(err)
	}
	defer authority.Close()
	for _, name := range []string{"conflict", "canonical-lock", "canonical-policy"} {
		test.Run(name, func(test *testing.T) {
			conflicting, err := NewAuthority("/fixture/"+name, new(workspaceaccess.Gate), fixtureCatalog(), 4096, 512)
			if conflicting != nil {
				conflicting.Close()
			}
			if !errors.Is(err, ErrDenied) || conflicting != nil {
				test.Fatal("conflicting storage authority accepted", err)
			}
		})
	}
	original := authority.protection.canonical
	authority.protection.canonical.PolicyDigest[0] ^= 1
	if err := authority.locked(func() error { test.Fatal("changed canonical record accepted"); return nil }); !errors.Is(err, ErrDenied) {
		test.Fatal("canonical record mismatch", err)
	}
	authority.protection.canonical = original
	if err := authority.locked(func() error { return nil }); err != nil {
		test.Fatal("canonical authority no longer usable", err)
	}
}

func TestConstructorFailureClosesProtection(test *testing.T) {
	requireProtectedFixture(test)
	policyPath := "/fixture/constructor/policy"
	policy, err := os.ReadFile(policyPath)
	if err != nil {
		test.Fatal(err)
	}
	for _, name := range []string{"invalid-source", "invalid-checksum", "canonical-policy", "journal-policy", "missing-policy", "success"} {
		test.Run(name, func(test *testing.T) {
			catalog := fixtureCatalog()
			entry := catalog["fixture"]
			switch name {
			case "invalid-source":
				entry.SourceURL = "http://example.org/data"
			case "invalid-checksum":
				entry.SHA256 = "invalid"
			case "canonical-policy":
				entry.Version = "different"
			case "journal-policy":
				if err := os.WriteFile(policyPath, []byte("different"), 0600); err != nil {
					test.Fatal(err)
				}
			case "missing-policy":
				if err := os.Remove(policyPath); err != nil {
					test.Fatal(err)
				}
			}
			if name == "journal-policy" || name == "missing-policy" {
				test.Cleanup(func() {
					if err := os.WriteFile(policyPath, policy, 0600); err != nil {
						test.Error(err)
					}
				})
			}
			catalog["fixture"] = entry
			before, err := os.ReadDir("/proc/self/fd")
			if err != nil {
				test.Fatal(err)
			}
			for range 8 {
				authority, err := NewAuthority("/fixture/constructor", new(workspaceaccess.Gate), catalog, 4096, 512)
				if name == "success" {
					if err != nil {
						test.Fatal(err)
					}
					if err := authority.locked(func() error { return nil }); err != nil {
						authority.Close()
						test.Fatal("ownership was not transferred", err)
					}
					if err := authority.Close(); err != nil {
						test.Fatal(err)
					}
				} else {
					if authority != nil {
						authority.Close()
					}
					if !errors.Is(err, ErrDenied) || authority != nil {
						test.Fatal("invalid constructor accepted", err)
					}
				}
			}
			after, err := os.ReadDir("/proc/self/fd")
			if err != nil || len(after) != len(before) {
				test.Fatalf("constructor descriptor count: before=%d after=%d error=%v", len(before), len(after), err)
			}
		})
	}
}

func TestOtherUIDDenied(t *testing.T) {
	if os.Getenv("DATASET_OTHER_UID") != "1" {
		t.Skip("executed by root provisioner as distinct UID 10002")
	}
	if os.Geteuid() != 10002 {
		t.Fatal("wrong worker UID")
	}
	if authority, err := NewAuthority("/fixture/grants", new(workspaceaccess.Gate), fixtureCatalog(), 4096, 512); err == nil {
		authority.Close()
		t.Fatal("worker opened authority journal")
	}
}

func TestHTTPClaimChild(t *testing.T) {
	if os.Getenv("DATASET_HTTP_CHILD") != "1" {
		t.Skip("independent Claim subprocess")
	}
	gate, err := workspaceaccess.New(os.Getenv("DATASET_GATE"))
	if err != nil {
		os.Exit(3)
	}
	authority, err := NewAuthority("/fixture/grants", gate, fixtureCatalog(), 4096, 512)
	if err != nil {
		os.Exit(3)
	}
	identity := workspaceaccess.Identity{SenderID: "1", GuildID: "2", ChannelID: "3", WorkspaceID: "workspace-1"}
	if _, err := authority.Claim(context.Background(), identity, "job-process", os.Getenv("DATASET_GRANT")); err != nil {
		os.Exit(4)
	}
	os.Exit(0)
}

func TestCrashJournalChild(t *testing.T) {
	if os.Getenv("DATASET_CRASH_CHILD") != "1" {
		t.Skip("crash subprocess")
	}
	authority, err := NewAuthority("/fixture/crash", new(workspaceaccess.Gate), fixtureCatalog(), 4096, 512)
	if err != nil {
		os.Exit(3)
	}
	err = authority.locked(func() error {
		file, err := authority.root.OpenFile("crash.pending", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		defer file.Close()
		if _, err = file.Write([]byte("uncertain")); err != nil {
			return err
		}
		if err = file.Sync(); err != nil {
			return err
		}
		if err = file.Close(); err != nil {
			return err
		}
		directory, err := authority.root.Open(".")
		if err != nil {
			return err
		}
		defer directory.Close()
		if err = directory.Sync(); err != nil {
			return err
		}
		if err := unix.Kill(os.Getpid(), unix.SIGKILL); err != nil {
			return err
		}
		return ErrDenied
	})
	if err != nil {
		os.Exit(4)
	}
}
func TestKilledProcessUncertainJournalRetained(t *testing.T) {
	requireProtectedFixture(t)
	baseline, err := NewAuthority("/fixture/crash", new(workspaceaccess.Gate), fixtureCatalog(), 4096, 512)
	if err != nil {
		t.Fatal(err)
	}
	defer baseline.Close()
	if err := baseline.locked(func() error {
		if charged, err := baseline.charged(); err != nil || charged != 1024 {
			t.Fatalf("unhealthy baseline accounting: %d %v", charged, err)
		}
		if _, err := baseline.root.Stat("crash.pending"); !os.IsNotExist(err) {
			t.Fatal("pending state predates crash", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestCrashJournalChild$")
	command.Env = append(os.Environ(), "DATASET_CRASH_CHILD=1")
	var exitError *exec.ExitError
	if err := command.Run(); ctx.Err() != nil || !errors.As(err, &exitError) {
		t.Fatalf("crash child did not reach expected SIGKILL: %v (context: %v)", err, ctx.Err())
	}
	status, ok := exitError.Sys().(syscall.WaitStatus)
	if !ok || !status.Signaled() || status.Signal() != syscall.SIGKILL {
		t.Fatalf("expected SIGKILL, got %v", exitError)
	}
	authority, err := NewAuthority("/fixture/crash", new(workspaceaccess.Gate), fixtureCatalog(), 4096, 512)
	if err != nil {
		t.Fatal(err)
	}
	defer authority.Close()
	if err := authority.locked(func() error {
		pending, err := authority.root.ReadFile("crash.pending")
		if err != nil || string(pending) != "uncertain" {
			t.Fatalf("expected crash pending state missing: %q %v", pending, err)
		}
		grant, err := authority.read(strings.Repeat("c", 64))
		if err != nil || grant.State != "claimed" || grant.Entry != fixtureCatalog()["fixture"] {
			t.Fatal("baseline claim lost", err)
		}
		if _, err := authority.charged(); !errors.Is(err, ErrDenied) {
			t.Fatal("crashed uncertainty released", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
