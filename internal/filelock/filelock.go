package filelock

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"syscall"
)

var (
	muMapMu sync.Mutex
	muMap   = make(map[string]*sync.Mutex)
)

func canonicalTarget(targetPath string) string {
	clean := filepath.Clean(targetPath)
	if abs, err := filepath.Abs(clean); err == nil {
		return abs
	}
	return clean
}

func mutexFor(key string) *sync.Mutex {
	muMapMu.Lock()
	defer muMapMu.Unlock()
	m, ok := muMap[key]
	if !ok {
		m = &sync.Mutex{}
		muMap[key] = m
	}
	return m
}

func lockFilePath(canonical string) string {
	sum := sha256.Sum256([]byte(canonical))
	dir := filepath.Join(os.TempDir(), fmt.Sprintf("stm-locks-%d", os.Getuid()))
	return filepath.Join(dir, hex.EncodeToString(sum[:16])+".lock")
}

// WithLock acquires both an in-process mutex and an exclusive OS flock keyed by
// targetPath while fn runs, without placing sidecar lock files next to targetPath.
func WithLock(targetPath string, fn func() error) error {
	canonical := canonicalTarget(targetPath)
	m := mutexFor(canonical)
	m.Lock()
	defer m.Unlock()

	lockPath := lockFilePath(canonical)
	lockDir := filepath.Dir(lockPath)
	if err := os.MkdirAll(lockDir, 0700); err != nil {
		return err
	}
	if info, err := os.Lstat(lockDir); err == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return fmt.Errorf("unsafe lock directory: %s", lockDir)
		}
	}

	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return err
	}
	defer f.Close()

	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	}()

	return fn()
}
