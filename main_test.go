package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestVersion(t *testing.T) {
	if version != "0.1.0-beta" && version != "dev" {
		t.Errorf("Expected version 0.1.0-beta or dev, got %s", version)
	}
}

func TestAcquireLockRejectsSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "victim")
	if err := os.WriteFile(target, []byte("keep"), 0600); err != nil {
		t.Fatalf("write victim: %v", err)
	}
	lockLink := filepath.Join(dir, "geforce_presence.lock")
	if err := os.Symlink(target, lockLink); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	if acquireLock(lockLink) {
		t.Fatal("acquireLock() succeeded on symlink lock path, want false")
	}
	got, err := os.ReadFile(target)
	if err != nil || string(got) != "keep" {
		t.Fatalf("victim file was modified: %q (err=%v)", string(got), err)
	}
}

func TestAcquireAndReleaseLock(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "geforce_presence.lock")
	if !acquireLock(lockPath) {
		t.Fatal("acquireLock() failed on fresh path")
	}
	defer releaseLock(lockPath)

	info, err := os.Lstat(lockPath)
	if err != nil {
		t.Fatalf("stat lock file: %v", err)
	}
	if info.Mode().Perm() != 0600 {
		t.Errorf("lock file mode = %o, want 0600", info.Mode().Perm())
	}
	if acquireLock(lockPath) {
		t.Fatal("second acquireLock() succeeded while current process holds lock")
	}
}

func TestAcquireLockReclaimsCorruptNonPositivePIDAndRejectsDir(t *testing.T) {
	for _, bogus := range []string{"0", "-1", "not-a-pid"} {
		lockPath := filepath.Join(t.TempDir(), "geforce_presence.lock")
		if err := os.WriteFile(lockPath, []byte(bogus), 0600); err != nil {
			t.Fatalf("write bogus lockfile %q: %v", bogus, err)
		}
		if !acquireLock(lockPath) {
			t.Fatalf("acquireLock() failed to reclaim corrupt lockfile with content %q", bogus)
		}
		releaseLock(lockPath)
	}

	dirLock := filepath.Join(t.TempDir(), "dir.lock")
	if err := os.Mkdir(dirLock, 0700); err != nil {
		t.Fatalf("mkdir dirLock: %v", err)
	}
	if acquireLock(dirLock) {
		t.Fatal("acquireLock() succeeded on directory path, want false")
	}
}
