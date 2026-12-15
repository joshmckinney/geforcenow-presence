package launcher

import (
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// DummyLauncher manages "fake" game processes to trick Discord detection.
type DummyLauncher struct {
	dummyDir string
	cmd      *exec.Cmd
}

// NewDummyLauncher creates a new DummyLauncher using a private per-user directory.
// It prefers $XDG_RUNTIME_DIR, then the user's cache directory, and finally a
// randomized 0700 temporary directory (never a predictable path under /tmp).
func NewDummyLauncher() *DummyLauncher {
	return &DummyLauncher{dummyDir: defaultDummyDir()}
}

func defaultDummyDir() string {
	if runtimeDir := strings.TrimSpace(os.Getenv("XDG_RUNTIME_DIR")); runtimeDir != "" {
		if info, err := os.Lstat(runtimeDir); err == nil && info.IsDir() && info.Mode()&os.ModeSymlink == 0 {
			if st, ok := info.Sys().(*syscall.Stat_t); !ok || int(st.Uid) == os.Getuid() {
				return filepath.Join(runtimeDir, "geforcenow-presence-dummies")
			}
		}
	}
	if cacheDir, err := os.UserCacheDir(); err == nil && cacheDir != "" {
		return filepath.Join(cacheDir, "geforcenow-presence", "geforcenow-presence-dummies")
	}
	return ""
}

// resolveDummyPath validates exeName and resolves it strictly inside dummyDir.
func resolveDummyPath(dummyDir, exeName string) (string, error) {
	if strings.ContainsRune(exeName, '\x00') {
		return "", fmt.Errorf("invalid dummy executable name: contains NUL byte")
	}
	normalized := strings.ReplaceAll(strings.TrimSpace(exeName), "\\", "/")
	if normalized == "" {
		return "", fmt.Errorf("invalid dummy executable name: empty")
	}
	if strings.HasPrefix(normalized, "/") || filepath.IsAbs(normalized) {
		return "", fmt.Errorf("unsafe dummy executable path: %q", exeName)
	}
	for _, seg := range strings.Split(normalized, "/") {
		if seg == ".." {
			return "", fmt.Errorf("unsafe dummy executable path traversal: %q", exeName)
		}
	}

	cleaned := filepath.Clean(filepath.FromSlash(normalized))
	if cleaned == "." || cleaned == ".." || filepath.IsAbs(cleaned) || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("unsafe dummy executable path: %q", exeName)
	}

	absBase, err := filepath.Abs(dummyDir)
	if err != nil {
		return "", fmt.Errorf("resolve dummy dir: %w", err)
	}
	absTarget := filepath.Join(absBase, cleaned)
	rel, err := filepath.Rel(absBase, absTarget)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("dummy executable escapes base directory: %q", exeName)
	}
	return absTarget, nil
}

func ensureSafeDir(baseDir, targetDir string) error {
	if err := os.MkdirAll(baseDir, 0700); err != nil {
		return fmt.Errorf("failed to create dummy base dir: %w", err)
	}
	if err := verifyOwnedNonSymlinkDir(baseDir); err != nil {
		return err
	}
	if err := os.Chmod(baseDir, 0700); err != nil {
		return fmt.Errorf("failed to tighten dummy base dir permissions: %w", err)
	}

	rel, err := filepath.Rel(baseDir, targetDir)
	if err != nil || strings.HasPrefix(rel, "..") {
		return fmt.Errorf("unsafe dummy target dir: %q", targetDir)
	}
	if rel == "." {
		return nil
	}

	cur := baseDir
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if part == "" || part == "." {
			continue
		}
		cur = filepath.Join(cur, part)
		if info, err := os.Lstat(cur); err == nil {
			if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
				return fmt.Errorf("refusing to use non-directory or symlink path %q", cur)
			}
			continue
		} else if !os.IsNotExist(err) {
			return fmt.Errorf("stat dummy subdir %q: %w", cur, err)
		}
		if err := os.Mkdir(cur, 0700); err != nil {
			return fmt.Errorf("failed to create dummy subdir %q: %w", cur, err)
		}
	}
	return nil
}

func verifyOwnedNonSymlinkDir(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return fmt.Errorf("stat dummy dir %q: %w", dir, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("refusing to use symlinked dummy dir %q", dir)
	}
	if !info.IsDir() {
		return fmt.Errorf("dummy dir path %q is not a directory", dir)
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() {
		return fmt.Errorf("dummy dir %q is not owned by current user", dir)
	}
	return nil
}

// Start spawns a dummy process with the given executable name.
func (l *DummyLauncher) Start(exeName string) (int, error) {
	l.Stop() // Ensure any previous dummy is stopped

	if l.dummyDir == "" {
		tmpDir, err := os.MkdirTemp("", "geforcenow-presence-dummies-*")
		if err != nil {
			return 0, fmt.Errorf("create fallback dummy dir: %w", err)
		}
		l.dummyDir = tmpDir
	}

	dummyPath, err := resolveDummyPath(l.dummyDir, exeName)
	if err != nil {
		return 0, err
	}

	absBase, err := filepath.Abs(l.dummyDir)
	if err != nil {
		return 0, fmt.Errorf("resolve dummy dir: %w", err)
	}
	if err := ensureSafeDir(absBase, filepath.Dir(dummyPath)); err != nil {
		return 0, err
	}

	// Copy a simple "no-op" binary to dummyPath so Discord observes the expected executable name.
	tailPath, err := exec.LookPath("tail")
	if err != nil {
		// Fallback to sleep if tail is not found
		tailPath, err = exec.LookPath("sleep")
		if err != nil {
			return 0, fmt.Errorf("could not find tail or sleep: %w", err)
		}
	}

	// Remove any existing entry at dummyPath without following symlinks.
	if info, err := os.Lstat(dummyPath); err == nil {
		if info.IsDir() {
			return 0, fmt.Errorf("dummy target path %q is a directory", dummyPath)
		}
		if err := os.Remove(dummyPath); err != nil {
			return 0, fmt.Errorf("failed to remove previous dummy entry: %w", err)
		}
	}

	// Atomically create a new owner-only executable without following symlinks.
	if err := copyExecutableExclusive(tailPath, dummyPath); err != nil {
		return 0, fmt.Errorf("failed to copy dummy binary: %w", err)
	}

	// Run it with -f /dev/null (for tail) or infinity (for sleep)
	var cmd *exec.Cmd
	if filepath.Base(tailPath) == "tail" {
		cmd = exec.Command(dummyPath, "-f", "/dev/null")
	} else {
		cmd = exec.Command(dummyPath, "infinity")
	}

	// Start the process in its own group so it doesn't get signals meant for us
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	if err := cmd.Start(); err != nil {
		return 0, fmt.Errorf("failed to start dummy process: %w", err)
	}

	l.cmd = cmd
	log.Printf("🚀 Started dummy process %s (PID %d)", exeName, cmd.Process.Pid)
	return cmd.Process.Pid, nil
}

// Stop terminates the currently running dummy process.
func (l *DummyLauncher) Stop() {
	if l.cmd != nil && l.cmd.Process != nil {
		log.Printf("🛑 Stopping dummy process (PID %d)", l.cmd.Process.Pid)
		// Try to kill the whole process group
		pgid, err := syscall.Getpgid(l.cmd.Process.Pid)
		if err == nil {
			_ = syscall.Kill(-pgid, syscall.SIGKILL)
		} else {
			_ = l.cmd.Process.Kill()
		}
		_ = l.cmd.Wait()
		l.cmd = nil
	}
}

func copyExecutableExclusive(src, dst string) error {
	source, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = source.Close() }()

	destination, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0700)
	if err != nil {
		return err
	}

	_, copyErr := io.Copy(destination, source)
	closeErr := destination.Close()
	if copyErr != nil {
		_ = os.Remove(dst)
		return copyErr
	}
	if closeErr != nil {
		_ = os.Remove(dst)
		return closeErr
	}
	return nil
}
