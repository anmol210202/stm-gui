package slsapi

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"
)

// DefaultPipePath is the fixed API file watched by AceSLS SLSsteam.
const DefaultPipePath = "/tmp/SLSsteam.API"

var (
	customPipePath string
	pipeMu         sync.RWMutex
)

// SetCustomPipePath overrides the pipe path for tests and non-standard setups.
func SetCustomPipePath(p string) {
	pipeMu.Lock()
	defer pipeMu.Unlock()
	customPipePath = p
}

// ResetPipePath clears a previous override.
func ResetPipePath() {
	SetCustomPipePath("")
}

// GetPipePath returns the active AceSLS API pipe path.
func GetPipePath() string {
	pipeMu.RLock()
	defer pipeMu.RUnlock()
	if customPipePath != "" {
		return customPipePath
	}
	return DefaultPipePath
}

func apiPathMode(path string) (os.FileMode, bool) {
	info, err := os.Lstat(path)
	if err != nil {
		return 0, false
	}
	return info.Mode(), true
}

func validAPIFile(path string) bool {
	mode, ok := apiPathMode(path)
	if !ok {
		return false
	}
	return mode.IsRegular() || mode&os.ModeNamedPipe != 0
}

// IsPipeAvailable reports whether the AceSLS API file is present and writable.
func IsPipeAvailable(path ...string) bool {
	p := GetPipePath()
	if len(path) > 0 && path[0] != "" {
		p = path[0]
	}
	return validAPIFile(p)
}

func validateCommand(cmd string) (string, error) {
	clean := strings.TrimSpace(cmd)
	if clean == "" {
		return "", fmt.Errorf("empty command")
	}
	if strings.ContainsAny(clean, "\r\n") {
		return "", fmt.Errorf("command contains a line break")
	}
	return clean, nil
}

// SendCommand writes one command line to the AceSLS API file.
func SendCommand(cmd string, path ...string) error {
	clean, err := validateCommand(cmd)
	if err != nil {
		return err
	}
	p := GetPipePath()
	if len(path) > 0 && path[0] != "" {
		p = path[0]
	}
	mode, ok := apiPathMode(p)
	if !ok {
		return fmt.Errorf("SLSsteam API file %s does not exist", p)
	}

	flags := syscall.O_WRONLY | syscall.O_NOFOLLOW | syscall.O_CLOEXEC
	if mode&os.ModeNamedPipe != 0 {
		flags |= syscall.O_NONBLOCK
	} else if mode.IsRegular() {
		flags |= syscall.O_TRUNC
	} else {
		return fmt.Errorf("SLSsteam API file %s is not a regular file or FIFO", p)
	}

	fd, err := syscall.Open(p, flags, 0)
	if err != nil {
		return fmt.Errorf("failed to open SLSsteam API file %s: %w", p, err)
	}
	f := os.NewFile(uintptr(fd), p)
	if f == nil {
		_ = syscall.Close(fd)
		return fmt.Errorf("failed to wrap SLSsteam API file %s", p)
	}
	defer f.Close()

	if _, err := f.WriteString(clean + "\n"); err != nil {
		return fmt.Errorf("failed to write to SLSsteam API file %s: %w", p, err)
	}
	return nil
}

// InstallApp queues a native download/install for an AppID in a library.
func InstallApp(appID int, libraryIdx int, path ...string) error {
	if appID <= 0 {
		return fmt.Errorf("invalid app ID: %d", appID)
	}
	if libraryIdx < 0 {
		libraryIdx = 0
	}
	return SendCommand(fmt.Sprintf("install|%d|%d", appID, libraryIdx), path...)
}

// UninstallApp queues removal of an AppID.
func UninstallApp(appID int, path ...string) error {
	if appID <= 0 {
		return fmt.Errorf("invalid app ID: %d", appID)
	}
	return SendCommand(fmt.Sprintf("uninstall|%d", appID), path...)
}

// GetCompat reads the compatibility tool setting for an AppID.
func GetCompat(appID int, path ...string) error {
	if appID <= 0 {
		return fmt.Errorf("invalid app ID: %d", appID)
	}
	return SendCommand(fmt.Sprintf("getcompat|%d", appID), path...)
}

// SetCompat sets the compatibility tool for an AppID.
func SetCompat(appID int, tool string, path ...string) error {
	if appID <= 0 {
		return fmt.Errorf("invalid app ID: %d", appID)
	}
	if strings.ContainsAny(tool, "|\r\n") {
		return fmt.Errorf("invalid compatibility tool name")
	}
	return SendCommand(fmt.Sprintf("setcompat|%d|%s", appID, tool), path...)
}

// DumpLibraries asks SLSsteam to report its library folders.
func DumpLibraries(path ...string) error {
	return SendCommand("dumplibraries", path...)
}

// ReloadLua asks SLSsteam to reload its Lua plugins.
func ReloadLua(path ...string) error {
	return SendCommand("reloadlua", path...)
}

// RetrySendCommandAsync retries a command in the background to bridge Steam
// scheduler delays. Callers that need success feedback should use SendCommand.
func RetrySendCommandAsync(cmd string, maxRetries int, delay time.Duration, path ...string) {
	if _, err := validateCommand(cmd); err != nil || maxRetries <= 0 {
		return
	}
	p := GetPipePath()
	if len(path) > 0 && path[0] != "" {
		p = path[0]
	}
	go func() {
		for i := 0; i < maxRetries; i++ {
			if err := SendCommand(cmd, p); err == nil {
				return
			}
			if i < maxRetries-1 {
				time.Sleep(delay)
			}
		}
	}()
}
