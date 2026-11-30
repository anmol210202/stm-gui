package launchhook

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"stm/internal/cheevo"
	"stm/internal/cloud"
	"stm/internal/config"
	"stm/internal/install"
	"stm/internal/steam"
	"stm/internal/updater"
)

var (
	notificationMu sync.RWMutex
	lookPath       = exec.LookPath
	execCommand    = exec.Command
)

var pollInterval = 100 * time.Millisecond
var cloudSyncDelay = 2 * time.Second
var publishLocalCloudApp = cloud.PublishLocalApp
var configureAllSLSConfigs = install.ConfigureAllSLSsteamConfigs

func notificationHooks() (func(string) (string, error), func(string, ...string) *exec.Cmd) {
	notificationMu.RLock()
	defer notificationMu.RUnlock()
	return lookPath, execCommand
}

func setNotificationHooks(lookPathFn func(string) (string, error), execCommandFn func(string, ...string) *exec.Cmd) {
	notificationMu.Lock()
	defer notificationMu.Unlock()
	lookPath = lookPathFn
	execCommand = execCommandFn
}

// SendNotification dispatches a user notification via desktop notify-send.
func SendNotification(title, body string, timeoutSeconds int) {
	if timeoutSeconds <= 0 {
		timeoutSeconds = 6
	}

	lookPathFn, execCommandFn := notificationHooks()
	notifySend, err := lookPathFn("notify-send")
	if err != nil || notifySend == "" {
		return
	}

	cmd := execCommandFn(notifySend,
		"-a", "Steam Tool Manager",
		"-i", "steam",
		"-t", strconv.Itoa(timeoutSeconds*1000),
		title, body)

	env := os.Environ()
	hasDbus := false
	for _, e := range env {
		if strings.HasPrefix(e, "DBUS_SESSION_BUS_ADDRESS=") {
			hasDbus = true
			break
		}
	}
	if !hasDbus {
		uid := os.Getuid()
		busPath := fmt.Sprintf("/run/user/%d/bus", uid)
		if fi, err := os.Stat(busPath); err == nil && (fi.Mode()&os.ModeSocket != 0) {
			env = append(env, fmt.Sprintf("DBUS_SESSION_BUS_ADDRESS=unix:path=%s", busPath))
		}
	}
	cmd.Env = env
	if err := cmd.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "stm: failed sending desktop notification: %v\n", err)
	}
}

func reportError(title string, err error) {
	if err == nil {
		return
	}
	fmt.Fprintf(os.Stderr, "stm: %s: %v\n", title, err)
	SendNotification(title, err.Error(), 6)
}

// CheckAndNotifyVersion checks if stm is up-to-date and sends a desktop notification.
func CheckAndNotifyVersion(currentVersion string, customManifest ...*config.Manifest) {
	debounceFile := filepath.Join(config.GetSTMDir(), ".last_launch_notify")
	if fi, err := os.Stat(debounceFile); err == nil {
		if time.Since(fi.ModTime()) < 20*time.Second {
			return
		}
	}
	_ = os.MkdirAll(filepath.Dir(debounceFile), 0755)
	_ = os.WriteFile(debounceFile, []byte(time.Now().Format(time.RFC3339)), 0644)

	var manifest *config.Manifest
	if len(customManifest) > 0 && customManifest[0] != nil {
		manifest = customManifest[0]
	} else {
		manifest = config.FetchLatestManifest()
	}

	hasUpdate, latestTag, updateErr := updater.CheckForUpdateDetailed(currentVersion, manifest)

	switch {
	case updateErr != nil:
		SendNotification("Steam Tool Manager",
			"Update check failed; skipping version notification.",
			6)
	case hasUpdate && latestTag != "":
		SendNotification("Steam Tool Manager",
			fmt.Sprintf("Update available! %s is out.\nRun 'stm update' in terminal to apply.", updater.DisplayVersion(latestTag)),
			8)
	default:
		SendNotification("Steam Tool Manager",
			fmt.Sprintf("%s (Active)\nYou are on the latest and greatest stm!", updater.DisplayVersion(currentVersion)),
			5)
	}

	if config.GetSteamAPIKey() == "" {
		SendNotification("Steam Tool Manager",
			"Automatic achievements active!\nRun 'stm cheevo set-key <KEY>' to enable schema sync.",
			6)
	}
}

// SyncCheevoInstalled generates achievement schemas in the background for all installed games.
func SyncCheevoInstalled(sdir string, apiKey string) {
	if sdir == "" || apiKey == "" {
		return
	}
	_, err := cheevo.GenerateForAllInstalled(nil, sdir, apiKey, "english", false)
	if err != nil {
		reportError("Achievement sync failed", err)
	}
}

// WatchGameLaunches monitors Steam's content_log.txt for game launch events
// and handles automatic background achievement schema caching.
func WatchGameLaunches(sdir string, apiKey string, stopCh <-chan struct{}) {
	if sdir == "" {
		return
	}

	logPath := filepath.Join(sdir, "logs/content_log.txt")
	reAppState := regexp.MustCompile(`AppID\s+(\d+)\s+state changed\s*:\s*(.*)`)

	for i := 0; i < 30; i++ {
		select {
		case <-stopCh:
			return
		default:
		}
		if _, err := os.Stat(logPath); err == nil {
			break
		}
		time.Sleep(time.Second)
	}

	file, err := os.Open(logPath)
	if err != nil {
		return
	}
	defer file.Close()

	_, _ = file.Seek(0, io.SeekEnd)
	reader := bufio.NewReader(file)

	processedRecently := make(map[int]time.Time)
	runningApps := make(map[int]bool)
	cloudPublishedRecently := make(map[int]time.Time)

	for {
		select {
		case <-stopCh:
			return
		default:
		}

		line, err := reader.ReadString('\n')
		if err == nil {
			m := reAppState.FindStringSubmatch(line)
			if len(m) <= 1 {
				continue
			}
			appID, convErr := strconv.Atoi(m[1])
			if convErr != nil || appID <= 0 {
				continue
			}

			state := m[2]
			if strings.Contains(state, "App Running") {
				last, seen := processedRecently[appID]
				if !seen || time.Since(last) > 10*time.Second {
					processedRecently[appID] = time.Now()
					if apiKey != "" {
						res, cheevoErr := cheevo.GenerateForApp(nil, sdir, apiKey, appID, "english", false)
						if cheevoErr != nil {
							reportError("Achievement sync failed", cheevoErr)
						} else if res != nil && res.SchemaWritten && res.AchievementCount > 0 {
							SendNotification("Steam Tool Manager",
								fmt.Sprintf("Achievements synced for %s (%d achievements)", res.GameName, res.AchievementCount),
								5)
						}
					}
				}
				runningApps[appID] = true
				continue
			}

			if !runningApps[appID] {
				continue
			}
			delete(runningApps, appID)

			lastPublish, seen := cloudPublishedRecently[appID]
			if seen && time.Since(lastPublish) <= 30*time.Second {
				continue
			}
			cloudPublishedRecently[appID] = time.Now()
			go publishCloudAppAfterExit(appID, stopCh)
		} else if err == io.EOF {
			time.Sleep(pollInterval)

			now := time.Now()
			for id, t := range processedRecently {
				if now.Sub(t) > time.Minute {
					delete(processedRecently, id)
				}
			}
			for id, t := range cloudPublishedRecently {
				if now.Sub(t) > time.Minute {
					delete(cloudPublishedRecently, id)
				}
			}

			if !steam.IsSteamRunning() {
				for appID := range runningApps {
					go publishCloudAppAfterExit(appID, stopCh)
				}
				return
			}
		} else {
			time.Sleep(pollInterval)
		}
	}
}

func publishCloudAppAfterExit(appID int, stopCh <-chan struct{}) {
	select {
	case <-time.After(cloudSyncDelay):
	case <-stopCh:
		return
	}

	res, err := publishLocalCloudApp(appID, "")
	if err != nil {
		SendNotification("Cloud save sync failed", fmt.Sprintf("AppID %d: %v", appID, err), 6)
		return
	}
	if res == nil {
		return
	}
	if res.Success {
		SendNotification("Cloud saves synced", fmt.Sprintf("%s (%d)", res.AppName, res.AppID), 5)
		return
	}
	SendNotification("Cloud save sync failed", fmt.Sprintf("%s (%d): %s", res.AppName, res.AppID, res.Message), 6)
}

// AcquireLock ensures only one launch-hook instance runs per session.
func AcquireLock() (func(), bool) {
	lockDir := config.GetSTMDir()
	_ = os.MkdirAll(lockDir, 0755)
	pidFile := filepath.Join(lockDir, "launchhook.pid")

	if data, err := os.ReadFile(pidFile); err == nil {
		if pid, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil && pid > 0 {
			if process, err := os.FindProcess(pid); err == nil {
				if err := process.Signal(syscall.Signal(0)); err == nil {
					return nil, false
				}
			}
		}
	}

	_ = os.WriteFile(pidFile, []byte(strconv.Itoa(os.Getpid())), 0644)
	unlock := func() {
		_ = os.Remove(pidFile)
	}
	return unlock, true
}

// RunLaunchHook executes the notification and background game launch monitoring.
func RunLaunchHook(currentVersion string) {
	unlock, acquired := AcquireLock()
	if !acquired {
		return
	}
	defer unlock()

	if err := configureAllSLSConfigs(); err != nil {
		reportError("SLSsteam config update failed", err)
	}

	CheckAndNotifyVersion(currentVersion)

	sdir, err := steam.FindSteamDir()
	if err != nil || sdir == "" {
		if err == nil {
			err = fmt.Errorf("steam directory could not be located")
		}
		reportError("Steam directory not found", err)
		return
	}

	apiKey := config.GetSteamAPIKey()
	if apiKey != "" {
		go SyncCheevoInstalled(sdir, apiKey)
	}

	WatchGameLaunches(sdir, apiKey, nil)
}
