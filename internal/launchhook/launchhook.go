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

	"stm/internal/assurance"
	"stm/internal/cheevo"
	"stm/internal/cloud"
	"stm/internal/cloudready"
	"stm/internal/config"
	"stm/internal/install"
	"stm/internal/slsapi"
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
var queueCloudPublish = cloud.QueuePublish
var runCloudPublishWorker = cloud.RunPublishWorker
var checkCloudHookMode = func() cloudready.Status {
	return cloudready.ApplyOverride(cloudready.Check())
}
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
			fmt.Sprintf("Update available! %s is out.\nRun 'stm system update' in terminal to apply.", updater.DisplayVersion(latestTag)),
			8)
	default:
		SendNotification("Steam Tool Manager",
			fmt.Sprintf("%s (Active)\nYou are on the latest and greatest stm!", updater.DisplayVersion(currentVersion)),
			5)
	}

	if config.GetSteamAPIKey() == "" && !assurance.SLSsteamSchemaFetchEnabled() {
		SendNotification("Steam Tool Manager",
			"Automatic achievements are inactive.\nEnable MaxSchemaTries or run 'stm game achievements set-key <KEY>'.",
			6)
	}
}

// NotifyCloudHookMode tells the user once when CloudRedirect cannot sync to a
// provider, or when it is running against local saves only.
func NotifyCloudHookMode(status cloudready.Status) {
	marker := filepath.Join(config.GetSTMDir(), ".last_cloud_mode")
	current := string(status.Mode) + "|" + status.Reason
	if data, err := os.ReadFile(marker); err == nil && strings.TrimSpace(string(data)) == current {
		if fi, statErr := os.Stat(marker); statErr == nil && time.Since(fi.ModTime()) < 24*time.Hour {
			return
		}
	}
	_ = os.MkdirAll(filepath.Dir(marker), 0755)
	_ = os.WriteFile(marker, []byte(current), 0644)

	title, body := cloudready.Notification(status)
	if title != "" {
		SendNotification(title, body, 8)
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
	var publishWG sync.WaitGroup
	defer publishWG.Wait()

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
			publishWG.Add(1)
			go func(id int) {
				defer publishWG.Done()
				publishCloudAppAfterExit(id, stopCh)
			}(appID)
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
					publishWG.Add(1)
					go func(id int) {
						defer publishWG.Done()
						publishCloudAppAfterExit(id, stopCh)
					}(appID)
				}
				return
			}
		} else {
			time.Sleep(pollInterval)
		}
	}
}

func publishCloudAppAfterExit(appID int, stopCh <-chan struct{}) {
	if !shouldPublishCloudApp(appID) {
		return
	}

	select {
	case <-time.After(cloudSyncDelay):
	case <-stopCh:
		return
	}

	mode := checkCloudHookMode()
	if !mode.CloudSyncReady {
		return
	}

	if err := queueCloudPublish(appID); err != nil {
		SendNotification("Cloud save sync failed", fmt.Sprintf("AppID %d: %v", appID, err), 6)
		return
	}
	SendNotification("Cloud save sync queued", fmt.Sprintf("AppID %d will sync in the background", appID), 5)
}

func shouldPublishCloudApp(appID int) bool {
	if appID <= 0 {
		return false
	}
	if _, owned := config.FamilyOwnedAppIDs()[appID]; owned {
		return false
	}
	cfgPath := filepath.Join(slsapi.ResolveSLSConfigDir(), "config.yaml")
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		return false
	}
	mgr := install.ParseSLSConfig(string(data))
	for _, id := range mgr.GetAppIDs("AdditionalApps") {
		if id == appID {
			return true
		}
	}
	return false
}

func reportCloudPublishResult(res *cloud.PublishResult, err error) {
	if err != nil {
		SendNotification("Cloud save sync failed", err.Error(), 6)
		return
	}
	if res == nil {
		return
	}
	SendNotification("Cloud saves synced", fmt.Sprintf("%s (%d)", res.AppName, res.AppID), 5)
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

	hookMode := checkCloudHookMode()
	NotifyCloudHookMode(hookMode)
	if hookMode.Inject() && hookMode.CloudSyncReady {
		go runCloudPublishWorker(nil, func() bool {
			mode := checkCloudHookMode()
			return mode.Inject() && mode.CloudSyncReady
		}, reportCloudPublishResult)
	}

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
