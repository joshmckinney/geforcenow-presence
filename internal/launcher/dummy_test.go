package launcher

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestDummyLauncher(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	l := NewDummyLauncher()
	exeName := "test-game-dummy"

	pid, err := l.Start(exeName)
	if err != nil {
		t.Fatalf("Failed to start dummy: %v", err)
	}
	defer l.Stop()

	if pid <= 0 {
		t.Errorf("Invalid PID: %d", pid)
	}

	dummyPath := filepath.Join(l.dummyDir, exeName)
	info, err := os.Stat(dummyPath)
	if os.IsNotExist(err) {
		t.Fatalf("Dummy executable not found at %s", dummyPath)
	}
	if err != nil {
		t.Fatalf("Stat dummy executable: %v", err)
	}
	if info.Mode().Perm() != 0700 {
		t.Errorf("Dummy executable mode = %o, want 0700", info.Mode().Perm())
	}

	dirInfo, err := os.Stat(l.dummyDir)
	if err != nil {
		t.Fatalf("Stat dummyDir: %v", err)
	}
	if dirInfo.Mode().Perm() != 0700 {
		t.Errorf("Dummy dir mode = %o, want 0700", dirInfo.Mode().Perm())
	}

	// Wait a moment for process to settle
	time.Sleep(100 * time.Millisecond)

	// Check if process is alive
	process, err := os.FindProcess(pid)
	if err != nil {
		t.Fatalf("Failed to find process: %v", err)
	}

	// On Unix, FindProcess always succeeds, we need to send signal 0
	err = process.Signal(os.Signal(syscall.Signal(0)))
	if err != nil {
		t.Errorf("Process %d is not running: %v", pid, err)
	}

	l.Stop()

	// Verify process is stopped
	time.Sleep(100 * time.Millisecond)
	err = process.Signal(os.Signal(syscall.Signal(0)))
	if err == nil {
		t.Errorf("Process %d is still running after Stop()", pid)
	}
}

// Fixed version of the test for better reliability
func TestDummyLauncherReliable(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	l := NewDummyLauncher()
	exeName := "test-game-logic"

	pid, err := l.Start(exeName)
	if err != nil {
		t.Fatalf("Failed to start: %v", err)
	}
	defer l.Stop()

	// Check if dummy file exists
	dummyPath := filepath.Join(l.dummyDir, exeName)
	if _, err := os.Stat(dummyPath); err != nil {
		t.Errorf("Dummy file missing: %v", err)
	}

	// Check process name via /proc
	commBytes, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "comm"))
	if err == nil {
		comm := strings.TrimSpace(string(commBytes))
		if comm != exeName {
			t.Errorf("Expected comm %s, got %s", exeName, comm)
		}
	}
}

func TestDummyLauncherNested(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	l := NewDummyLauncher()
	exeName := "folder/test-game-nested.exe"

	_, err := l.Start(exeName)
	if err != nil {
		t.Fatalf("Failed to start: %v", err)
	}
	defer l.Stop()

	// Check if dummy file exists
	dummyPath := filepath.Join(l.dummyDir, exeName)
	if _, err := os.Stat(dummyPath); err != nil {
		t.Errorf("Nested dummy file missing: %v", err)
	}
}

func TestDummyLauncherRejectsUnsafePaths(t *testing.T) {
	l := &DummyLauncher{dummyDir: filepath.Join(t.TempDir(), "geforcenow-presence-dummies")}

	unsafeNames := []string{
		"",
		"   ",
		".",
		"..",
		"../escape.exe",
		"sub/../../escape.exe",
		"/tmp/absolute.exe",
		`..\..\windows-escape.exe`,
		`\absolute.exe`,
		"bad\x00name.exe",
	}

	for _, name := range unsafeNames {
		t.Run(name, func(t *testing.T) {
			if _, err := l.Start(name); err == nil {
				l.Stop()
				t.Fatalf("Start(%q) succeeded, want error", name)
			}
		})
	}
}

func TestDummyLauncherRejectsSymlinkSubdir(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	dummyDir := filepath.Join(root, "geforcenow-presence-dummies")
	if err := os.MkdirAll(dummyDir, 0700); err != nil {
		t.Fatalf("mkdir dummyDir: %v", err)
	}
	if err := os.Symlink(outside, filepath.Join(dummyDir, "linked")); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	l := &DummyLauncher{dummyDir: dummyDir}
	if _, err := l.Start("linked/escape.exe"); err == nil {
		l.Stop()
		t.Fatal("Start through symlinked subdirectory succeeded, want error")
	}
	if _, err := os.Stat(filepath.Join(outside, "escape.exe")); !os.IsNotExist(err) {
		t.Fatalf("escape.exe was written outside dummyDir")
	}
}

func TestDummyLauncherPrefersXDGRuntimeDir(t *testing.T) {
	rt := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", rt)
	l := NewDummyLauncher()

	want := filepath.Join(rt, "geforcenow-presence-dummies")
	if l.dummyDir != want {
		t.Fatalf("dummyDir = %q, want %q", l.dummyDir, want)
	}
}
