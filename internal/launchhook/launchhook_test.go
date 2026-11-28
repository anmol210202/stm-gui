package launchhook

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"stm/internal/cheevo"
	"stm/internal/cloud"
	"stm/internal/config"
	"stm/internal/steam"
)

type notificationRecorder struct {
	mu    sync.Mutex
	calls [][]string
}

func withNotificationRecorder(t *testing.T) *notificationRecorder {
	t.Helper()
	origLookPath, origExecCommand := notificationHooks()
	recorder := &notificationRecorder{}

	setNotificationHooks(
		func(string) (string, error) { return "/usr/bin/notify-send", nil },
		func(name string, args ...string) *exec.Cmd {
			call := append([]string{name}, args...)
			recorder.mu.Lock()
			recorder.calls = append(recorder.calls, call)
			recorder.mu.Unlock()
			return exec.Command("true")
		},
	)
	t.Cleanup(func() { setNotificationHooks(origLookPath, origExecCommand) })
	return recorder
}

func (r *notificationRecorder) contains(text string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, call := range r.calls {
		for _, arg := range call {
			if strings.Contains(arg, text) {
				return true
			}
		}
	}
	return false
}

func withSilentNotifications(t *testing.T) {
	t.Helper()
	origLookPath, origExecCommand := notificationHooks()
	setNotificationHooks(
		func(string) (string, error) { return "", errors.New("notify-send unavailable") },
		origExecCommand,
	)
	t.Cleanup(func() { setNotificationHooks(origLookPath, origExecCommand) })
}

func stubConfigSync(t *testing.T) <-chan struct{} {
	t.Helper()
	orig := configureAllSLSConfigs
	synced := make(chan struct{}, 1)
	configureAllSLSConfigs = func() error {
		select {
		case synced <- struct{}{}:
		default:
		}
		return nil
	}
	t.Cleanup(func() { configureAllSLSConfigs = orig })
	return synced
}

func waitForSignal(ch <-chan struct{}, timeout time.Duration) bool {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-ch:
		return true
	case <-timer.C:
		return false
	}
}

func waitForCondition(timeout time.Duration, cond func() bool) bool {
	deadline := time.Now().Add(timeout)
	for {
		if cond() {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func appendLogLine(path, line string) {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0644)
	if err == nil {
		_, _ = f.WriteString(line + "\n")
		_ = f.Close()
	}
}

func signalUntilObserved(path, line string, observed <-chan struct{}, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		appendLogLine(path, line)
		if waitForSignal(observed, 10*time.Millisecond) {
			return true
		}
	}
	return false
}

func TestSendNotification(t *testing.T) {
	recorder := withNotificationRecorder(t)

	SendNotification("Test Title", "Test Body Message", 5)

	if len(recorder.calls) != 1 {
		t.Fatalf("expected one notify-send invocation, got %d", len(recorder.calls))
	}
	call := recorder.calls[0]
	if filepath.Base(call[0]) != "notify-send" {
		t.Fatalf("expected notify-send, got %q", call[0])
	}
	if !recorder.contains("Test Title") || !recorder.contains("Test Body Message") {
		t.Fatalf("notification title or body missing: %v", call)
	}
	if !recorder.contains("5000") {
		t.Fatalf("expected timeout 5000ms in notification call: %v", call)
	}
}

func TestCheckAndNotifyVersion(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("STEAM_DIR", "")
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("STEAM_API_KEY", "")

	recorder := withNotificationRecorder(t)

	CheckAndNotifyVersion("1.4.1", &config.Manifest{LatestSTMVersion: "v2.0.0"})
	if !recorder.contains("Update available!") {
		t.Fatalf("expected update notification, got %v", recorder.calls)
	}

	debounceFile := filepath.Join(config.GetSTMDir(), ".last_launch_notify")
	if err := os.Remove(debounceFile); err != nil {
		t.Fatalf("failed clearing debounce marker: %v", err)
	}
	recorder.calls = nil

	CheckAndNotifyVersion("1.4.4", &config.Manifest{LatestSTMVersion: "v1.4.4"})
	if !recorder.contains("latest and greatest") {
		t.Fatalf("expected up-to-date notification, got %v", recorder.calls)
	}
	if !recorder.contains("stm cheevo set-key") {
		t.Fatalf("expected Steam API key reminder, got %v", recorder.calls)
	}
}

func TestAcquireLock(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("STEAM_DIR", "")
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")

	unlock1, acquired1 := AcquireLock()
	if !acquired1 {
		t.Fatalf("expected to acquire lock on first call")
	}

	_, acquired2 := AcquireLock()
	if acquired2 {
		t.Errorf("expected second lock attempt to fail while process is alive")
	}

	unlock1()

	unlock3, acquired3 := AcquireLock()
	if !acquired3 {
		t.Fatalf("expected to re-acquire lock after unlock")
	}
	unlock3()
}

func TestWatchGameLaunches(t *testing.T) {
	withSilentNotifications(t)
	synced := stubConfigSync(t)

	tempSteam := t.TempDir()
	logsDir := filepath.Join(tempSteam, "logs")
	_ = os.MkdirAll(logsDir, 0755)
	logFile := filepath.Join(logsDir, "content_log.txt")
	_ = os.WriteFile(logFile, []byte("[2026-11-23 18:00:00] AppID 100 state changed : None\n"), 0644)

	origIsSteamRunning := steam.IsSteamRunning
	steam.IsSteamRunning = func() bool { return true }
	t.Cleanup(func() { steam.IsSteamRunning = origIsSteamRunning })

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintln(w, `{
			"game": {
				"gameName": "Mock Game",
				"gameVersion": "1.0",
				"availableGameStats": {
					"achievements": [
						{"name": "ACH_1", "displayName": "First Achievement", "hidden": 0, "icon": "icon.jpg", "icongray": "icongray.jpg"}
					]
				}
			}
		}`)
	}))
	t.Cleanup(server.Close)

	origURL := cheevo.SteamAPIBaseURL
	cheevo.SteamAPIBaseURL = server.URL
	t.Cleanup(func() { cheevo.SteamAPIBaseURL = origURL })

	origPollInterval := pollInterval
	pollInterval = 5 * time.Millisecond
	t.Cleanup(func() { pollInterval = origPollInterval })

	schemaPath := filepath.Join(tempSteam, "appcache/stats/UserGameStatsSchema_730.bin")
	stopCh := make(chan struct{})
	watcherDone := make(chan struct{})
	go func() {
		WatchGameLaunches(tempSteam, "mock_api_key", stopCh)
		close(watcherDone)
	}()

	if !signalUntilObserved(logFile, "AppID 730 state changed : App Running ,", synced, 2*time.Second) {
		close(stopCh)
		<-watcherDone
		t.Fatal("game launch event was not processed")
	}
	if !waitForCondition(2*time.Second, func() bool {
		fi, err := os.Stat(schemaPath)
		return err == nil && fi.Size() > 0
	}) {
		close(stopCh)
		<-watcherDone
		t.Fatal("expected UserGameStatsSchema_730.bin to be generated upon game launch")
	}

	close(stopCh)
	<-watcherDone
}

func TestWatchGameLaunchesDoesNotModifyLaunchOptions(t *testing.T) {
	withSilentNotifications(t)
	synced := stubConfigSync(t)

	tempSteam := t.TempDir()
	logsDir := filepath.Join(tempSteam, "logs")
	_ = os.MkdirAll(logsDir, 0755)
	logFile := filepath.Join(logsDir, "content_log.txt")
	_ = os.WriteFile(logFile, []byte("[2026-11-23 18:00:00] AppID 100 state changed : None\n"), 0644)

	origIsSteamRunning := steam.IsSteamRunning
	steam.IsSteamRunning = func() bool { return true }
	t.Cleanup(func() { steam.IsSteamRunning = origIsSteamRunning })

	origPollInterval := pollInterval
	pollInterval = 5 * time.Millisecond
	t.Cleanup(func() { pollInterval = origPollInterval })

	gameDir := filepath.Join(tempSteam, "steamapps/common/TestGame")
	_ = os.MkdirAll(gameDir, 0755)
	_ = os.WriteFile(filepath.Join(gameDir, "TestGame.exe"), []byte("exe"), 0755)
	_ = os.WriteFile(filepath.Join(gameDir, "version.dll"), []byte("proxy"), 0644)

	manifestPath := filepath.Join(tempSteam, "steamapps/appmanifest_888.acf")
	_ = os.WriteFile(manifestPath, []byte(`"AppState" { "appid" "888" "installdir" "TestGame" }`), 0644)

	userCfgDir := filepath.Join(tempSteam, "userdata/12345/config")
	_ = os.MkdirAll(userCfgDir, 0755)
	userCfg := filepath.Join(userCfgDir, "localconfig.vdf")
	originalCfg := `"UserLocalConfigStore" { "Software" { "Valve" { "Steam" { "apps" { "888" { "LaunchOptions" "" } } } } } }`
	_ = os.WriteFile(userCfg, []byte(originalCfg), 0644)

	stopCh := make(chan struct{})
	watcherDone := make(chan struct{})
	go func() {
		WatchGameLaunches(tempSteam, "", stopCh)
		close(watcherDone)
	}()

	if !signalUntilObserved(logFile, "AppID 888 state changed : App Running ,", synced, 2*time.Second) {
		close(stopCh)
		<-watcherDone
		t.Fatal("game launch event was not processed")
	}

	close(stopCh)
	<-watcherDone

	data, err := os.ReadFile(userCfg)
	if err != nil {
		t.Fatalf("failed to read userCfg: %v", err)
	}
	if string(data) != originalCfg {
		t.Errorf("WatchGameLaunches must NOT modify LaunchOptions behind user's back; got: %s", string(data))
	}
}

func TestWatchGameLaunchesAutoSyncsCloudOnExit(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("STEAM_DIR", "")
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")

	withSilentNotifications(t)
	synced := stubConfigSync(t)

	tempSteam := t.TempDir()
	logsDir := filepath.Join(tempSteam, "logs")
	_ = os.MkdirAll(logsDir, 0755)
	logFile := filepath.Join(logsDir, "content_log.txt")
	_ = os.WriteFile(logFile, []byte("[2026-11-23 18:00:00] AppID 100 state changed : None\n"), 0644)

	origSteamRunning := steam.IsSteamRunning
	steam.IsSteamRunning = func() bool { return true }
	t.Cleanup(func() { steam.IsSteamRunning = origSteamRunning })

	origDelay := cloudSyncDelay
	cloudSyncDelay = 5 * time.Millisecond
	t.Cleanup(func() { cloudSyncDelay = origDelay })

	origPollInterval := pollInterval
	pollInterval = 5 * time.Millisecond
	t.Cleanup(func() { pollInterval = origPollInterval })

	origPublish := publishLocalCloudApp
	published := make(chan int, 4)
	publishLocalCloudApp = func(appID int, accountID string) (*cloud.PublishResult, error) {
		published <- appID
		return &cloud.PublishResult{Success: true, AppID: appID, AppName: "Mock Game", Message: "published"}, nil
	}
	t.Cleanup(func() { publishLocalCloudApp = origPublish })

	stopCh := make(chan struct{})
	watcherDone := make(chan struct{})
	go func() {
		WatchGameLaunches(tempSteam, "", stopCh)
		close(watcherDone)
	}()

	if !signalUntilObserved(logFile, "AppID 730 state changed : App Running ,", synced, 2*time.Second) {
		close(stopCh)
		<-watcherDone
		t.Fatal("game launch event was not processed")
	}

	appendLogLine(logFile, "AppID 730 state changed : Fully Installed,")
	select {
	case appID := <-published:
		if appID != 730 {
			t.Fatalf("expected publish for AppID 730, got %d", appID)
		}
	case <-time.After(2 * time.Second):
		close(stopCh)
		<-watcherDone
		t.Fatal("expected cloud publish after game exit")
	}

	close(stopCh)
	<-watcherDone
}

func TestWatchGameLaunchesReportsConfigSyncFailure(t *testing.T) {
	tempSteam := t.TempDir()
	logsDir := filepath.Join(tempSteam, "logs")
	_ = os.MkdirAll(logsDir, 0755)
	logFile := filepath.Join(logsDir, "content_log.txt")
	_ = os.WriteFile(logFile, []byte("[2026-11-23 18:00:00] AppID 100 state changed : None\n"), 0644)

	recorder := withNotificationRecorder(t)

	origIsSteamRunning := steam.IsSteamRunning
	steam.IsSteamRunning = func() bool { return true }
	t.Cleanup(func() { steam.IsSteamRunning = origIsSteamRunning })

	origPollInterval := pollInterval
	pollInterval = 5 * time.Millisecond
	t.Cleanup(func() { pollInterval = origPollInterval })

	synced := make(chan struct{}, 1)
	origConfigure := configureAllSLSConfigs
	configureAllSLSConfigs = func() error {
		select {
		case synced <- struct{}{}:
		default:
		}
		return errors.New("config sync failed")
	}
	t.Cleanup(func() { configureAllSLSConfigs = origConfigure })

	stopCh := make(chan struct{})
	watcherDone := make(chan struct{})
	go func() {
		WatchGameLaunches(tempSteam, "", stopCh)
		close(watcherDone)
	}()

	if !signalUntilObserved(logFile, "AppID 730 state changed : App Running ,", synced, 2*time.Second) {
		close(stopCh)
		<-watcherDone
		t.Fatal("game launch event was not processed")
	}
	if !waitForCondition(2*time.Second, func() bool { return recorder.contains("config sync failed") }) {
		close(stopCh)
		<-watcherDone
		t.Fatal("expected config sync failure to be reported")
	}

	close(stopCh)
	<-watcherDone
}
