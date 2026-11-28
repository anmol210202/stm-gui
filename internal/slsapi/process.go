package slsapi

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// SystemStatus holds diagnostic information about Steam, AceSLS, and IPC.
type SystemStatus struct {
	SteamRunning       bool
	SteamPIDs          []int
	SLSsteamInjected   bool
	PipeAvailable      bool
	FileWatcherHealthy bool
	ConfigDir          string
	LogPath            string
}

// FindSteamPIDs scans /proc for Steam client processes.
func FindSteamPIDs() ([]int, error) {
	procDir, err := os.Open("/proc")
	if err != nil {
		return nil, fmt.Errorf("unable to read /proc: %w", err)
	}
	defer procDir.Close()

	names, err := procDir.Readdirnames(-1)
	if err != nil {
		return nil, err
	}

	var pids []int
	for _, name := range names {
		pid, err := strconv.Atoi(name)
		if err != nil {
			continue
		}
		commBytes, err := os.ReadFile(filepath.Join("/proc", name, "comm"))
		if err != nil {
			continue
		}
		switch strings.TrimSpace(string(commBytes)) {
		case "steam", "steamwebhelper":
			pids = append(pids, pid)
		}
	}
	return pids, nil
}

// CheckSLSsteamInjected inspects process maps for the AceSLS hook.
func CheckSLSsteamInjected(pids []int) bool {
	home, err := os.UserHomeDir()
	hook := []byte("SLSsteam.so")
	if err == nil && home != "" {
		hook = []byte(filepath.Join(home, ".local", "share", "SLSsteam", "SLSsteam.so"))
	}
	for _, pid := range pids {
		data, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "maps"))
		if err != nil {
			continue
		}
		if bytes.Contains(data, hook) {
			return true
		}
	}
	return false
}

// DefaultLogPath returns the AceSLS hook log location.
func DefaultLogPath() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		home = os.Getenv("HOME")
	}
	return filepath.Join(home, ".SLSsteam.log")
}

// CheckFileWatcherHealthy reads the tail of the log for crash signatures.
func CheckFileWatcherHealthy(logPath string) bool {
	if logPath == "" {
		logPath = DefaultLogPath()
	}
	info, err := os.Stat(logPath)
	if err != nil || info.Size() == 0 {
		return true
	}

	f, err := os.Open(logPath)
	if err != nil {
		return true
	}
	defer f.Close()

	const tailSize = int64(65536)
	offset := int64(0)
	if info.Size() > tailSize {
		offset = info.Size() - tailSize
	}
	buf := make([]byte, info.Size()-offset)
	n, err := f.ReadAt(buf, offset)
	if err != nil && err != io.EOF {
		return true
	}
	buf = buf[:n]

	if bytes.Contains(buf, []byte("Failed to read from FileWatcher")) {
		return time.Since(info.ModTime()) >= 5*time.Minute
	}
	return true
}

// ResolveSLSConfigDir returns the active AceSLS config directory.
func ResolveSLSConfigDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		home = os.Getenv("HOME")
	}
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "SLSsteam")
	}
	return filepath.Join(home, ".config", "SLSsteam")
}

// GetSystemStatus queries the complete diagnostic state.
func GetSystemStatus() SystemStatus {
	pids, _ := FindSteamPIDs()
	return SystemStatus{
		SteamRunning:       len(pids) > 0,
		SteamPIDs:          pids,
		SLSsteamInjected:   CheckSLSsteamInjected(pids),
		PipeAvailable:      IsPipeAvailable(),
		FileWatcherHealthy: CheckFileWatcherHealthy(DefaultLogPath()),
		ConfigDir:          ResolveSLSConfigDir(),
		LogPath:            DefaultLogPath(),
	}
}
