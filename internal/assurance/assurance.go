package assurance

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"stm/internal/appstate"
	"stm/internal/cheevo"
	"stm/internal/cloud"
	"stm/internal/cloudready"
	"stm/internal/config"
	"stm/internal/install"
	"stm/internal/paths"
	"stm/internal/steam"
)

type Status struct {
	Ready    bool     `json:"ready"`
	Issues   []string `json:"issues,omitempty"`
	Warnings []string `json:"warnings,omitempty"`
}

type SaveStatus struct {
	Status
	Provider      string `json:"provider,omitempty"`
	Authenticated bool   `json:"authenticated"`
	AccountID     string `json:"account_id,omitempty"`
}

type AchievementStatus struct {
	Status
	SteamDir      string         `json:"steam_dir,omitempty"`
	BaseAppID     int            `json:"base_app_id"`
	CheckedAppIDs []int          `json:"checked_app_ids,omitempty"`
	SchemaPresent map[int]bool   `json:"schema_present,omitempty"`
	Skipped       map[int]string `json:"skipped,omitempty"`
}

var (
	getCloudStatus       = cloud.GetCloudStatus
	getCloudConfig       = cloud.GetCloudConfig
	findSteamDir         = steam.FindSteamDir
	detectSteamArch      = steam.DetectSteamArch
	detectElfClass       = steam.DetectElfClass
	findSteamAccountIDs  = cheevo.FindSteamAccountIDs
	generateForApp       = cheevo.GenerateForApp
	getSteamAPIKey       = config.GetSteamAPIKey
	findInstalledAppIDs  = cheevo.FindInstalledAppIDs
	loadAchievementSkips = loadPersistedAchievementSkips
	schemaFetchEnabled   = SLSsteamSchemaFetchEnabled
)

// SLSsteamSchemaFetchEnabled reports whether SLSsteam is configured to fetch
// achievement schemas at game launch. A missing MaxSchemaTries is treated as
// enabled because upstream defaults to 10.
func SLSsteamSchemaFetchEnabled() bool {
	for _, path := range install.GetSLSsteamConfigPaths() {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		value, ok := install.ParseSLSConfig(string(data)).GetScalar("MaxSchemaTries")
		if !ok {
			return true
		}
		tries, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil {
			return true
		}
		return tries > 0
	}
	return true
}

func loadPersistedAchievementSkips(appID int) map[int]string {
	record, ok, err := appstate.Get(appID)
	if err != nil || !ok {
		return nil
	}
	skips := make(map[int]string)
	for id, reason := range record.Achievements.Skipped {
		if id > 0 && reason != "" {
			skips[id] = reason
		}
	}
	return skips
}

func CheckSaves() SaveStatus {
	status := SaveStatus{}
	status.Ready = true
	status.Provider = "gdrive"
	hookMode := cloudready.ApplyOverride(cloudready.Check())

	cloudCfg, err := getCloudConfig()
	if err != nil {
		status.addIssue(fmt.Sprintf("CloudRedirect config unavailable: %v", err))
	} else {
		if cloudCfg.Provider != "" {
			status.Provider = cloudCfg.Provider
		}
		if (cloudCfg.StatsSyncEnabled || cloudCfg.SyncAchievements || cloudCfg.SyncPlaytime) && strings.TrimSpace(getSteamAPIKey()) != "" {
			status.addWarning("CloudRedirect achievement and playtime sync is enabled; run 'stm cloud stats off' to avoid startup latency")
		}
	}

	cloudStatus, err := getCloudStatus()
	if err != nil {
		status.addWarning(fmt.Sprintf("CloudRedirect status unavailable: %v", err))
	} else {
		status.Authenticated = cloudStatus.Authenticated
		status.AccountID = cloudStatus.AccountID
		if !cloudStatus.CLIInstalled && hookMode.CloudSyncReady {
			status.addIssue("cloud_redirect_cli is not installed")
		} else if !cloudStatus.CLIInstalled {
			status.addWarning("cloud_redirect_cli is not installed; cloud saves are local-only")
		}
		if !cloudStatus.Authenticated && hookMode.CloudSyncReady {
			status.addIssue("CloudRedirect is not authenticated")
		} else if !cloudStatus.Authenticated {
			status.addWarning("CloudRedirect is not authenticated; cloud saves are local-only")
		}
	}

	if err := checkCloudEnabledInSLSConfig(); err != nil {
		status.addIssue(err.Error())
	}

	if err := checkCloudHook(); err != nil {
		status.addIssue(err.Error())
	}

	if hookMode.Inject() && !hookMode.CloudSyncReady {
		status.addWarning("CloudRedirect is running in local-only mode; provider sync is disabled")
	}

	if steam.IsSteamRunning() {
		if !steam.IsSLSsteamInjectedInRunningSteam() {
			status.addIssue("running Steam does not have the AceSLS hook loaded")
		}
		if !steam.IsCloudRedirectInjectedInRunningSteam() && hookMode.Inject() {
			status.addIssue("running Steam does not have the CloudRedirect hook loaded")
		} else if !steam.IsCloudRedirectInjectedInRunningSteam() {
			status.addWarning("running Steam does not have the CloudRedirect hook loaded; local save hook was skipped")
		}
	} else {
		status.addWarning("Steam is not running; in-memory CloudRedirect check was skipped")
	}

	status.Ready = len(status.Issues) == 0
	return status
}

func EnsureSaves(appID int) SaveStatus {
	status := CheckSaves()
	if appID <= 0 || !status.Ready {
		return status
	}

	cloudStatus, err := getCloudStatus()
	if err != nil || cloudStatus == nil {
		return status
	}
	for _, app := range cloudStatus.Apps {
		if app.AppID == appID {
			return status
		}
	}
	status.addWarning(fmt.Sprintf("no CloudRedirect save entry for app %d yet; it will be published after first exit", appID))
	return status
}

func CheckAchievements(appID int, dlcIDs []int) AchievementStatus {
	return CheckAchievementsWithSkips(appID, dlcIDs, loadAchievementSkips(appID))
}

func CheckAchievementsWithSkips(appID int, dlcIDs []int, skipped map[int]string) AchievementStatus {
	status := AchievementStatus{
		BaseAppID:     appID,
		CheckedAppIDs: collectAppIDs(appID, dlcIDs),
		SchemaPresent: make(map[int]bool),
		Skipped:       make(map[int]string),
	}
	status.Ready = true
	for id, reason := range skipped {
		status.Skipped[id] = reason
	}

	sdir, err := findSteamDir()
	if err != nil || sdir == "" {
		status.addIssue("Steam directory could not be located for achievement schemas")
		return status
	}
	status.SteamDir = sdir

	accountIDs, err := findSteamAccountIDs(sdir)
	if err != nil {
		status.addIssue(fmt.Sprintf("Steam accounts could not be discovered: %v", err))
	}

	statsDir := filepath.Join(sdir, "appcache", "stats")
	apiKeyMissing := getSteamAPIKey() == ""
	fetchEnabled := schemaFetchEnabled()
	var deferredSchemas []int

	for _, id := range status.CheckedAppIDs {
		schemaPath := filepath.Join(statsDir, fmt.Sprintf("UserGameStatsSchema_%d.bin", id))
		fi, err := os.Stat(schemaPath)
		if err != nil || fi.IsDir() || fi.Size() == 0 {
			if reason, ok := status.Skipped[id]; ok {
				status.addWarning(fmt.Sprintf("app %d skipped: %s", id, reason))
				continue
			}
			if fetchEnabled {
				deferredSchemas = append(deferredSchemas, id)
				continue
			}
			status.addIssue(fmt.Sprintf("achievement schema missing for app %d", id))
			if apiKeyMissing {
				status.addIssue("Steam Web API key is required to generate achievement schemas")
				apiKeyMissing = false
			}
			continue
		}
		status.SchemaPresent[id] = true

		for _, accountID := range accountIDs {
			userPath := filepath.Join(statsDir, fmt.Sprintf("UserGameStats_%d_%d.bin", accountID, id))
			userInfo, err := os.Stat(userPath)
			if err != nil || userInfo.IsDir() || userInfo.Size() == 0 {
				status.addIssue(fmt.Sprintf("achievement stats stub missing for account %d / app %d", accountID, id))
			}
		}
	}
	if len(deferredSchemas) > 0 {
		status.addWarning(fmt.Sprintf("achievement schemas for app(s) %v will be fetched by SLSsteam on first launch", deferredSchemas))
	}

	status.Ready = len(status.Issues) == 0
	return status
}

func EnsureAchievements(appID int, dlcIDs []int) AchievementStatus {
	status := CheckAchievementsWithSkips(appID, dlcIDs, nil)
	if status.Ready {
		return status
	}
	if status.SteamDir == "" {
		return status
	}

	apiKey := getSteamAPIKey()
	if apiKey == "" {
		if schemaFetchEnabled() {
			status.addWarning("achievement schemas will be fetched by SLSsteam at game launch")
			status.Ready = len(status.Issues) == 0
			return status
		}
		status.addIssue("Steam Web API key is required to generate achievement schemas")
		status.Ready = false
		return status
	}

	accountIDs, _ := findSteamAccountIDs(status.SteamDir)
	statsDir := filepath.Join(status.SteamDir, "appcache", "stats")

	skipped := make(map[int]string)
	for _, id := range collectAppIDs(appID, dlcIDs) {
		if status.SchemaPresent[id] && achievementStubsReady(statsDir, accountIDs, id) {
			continue
		}
		result, err := generateForApp(nil, status.SteamDir, apiKey, id, "english", false)
		if err != nil {
			message := strings.ToLower(err.Error())
			if strings.Contains(message, "no game stats or achievements available") || strings.Contains(message, "not found on steam") {
				skipped[id] = "no Steam achievement schema"
				continue
			}
			status.addIssue(fmt.Sprintf("achievement schema generation failed for app %d: %v", id, err))
			continue
		}
		if result != nil && !result.Skipped && result.AchievementCount == 0 {
			skipped[id] = "no achievements reported by Steam"
		}
	}

	return CheckAchievementsWithSkips(appID, dlcIDs, skipped)
}

func achievementStubsReady(statsDir string, accountIDs []uint32, appID int) bool {
	for _, accountID := range accountIDs {
		path := filepath.Join(statsDir, fmt.Sprintf("UserGameStats_%d_%d.bin", accountID, appID))
		fi, err := os.Stat(path)
		if err != nil || fi.IsDir() || fi.Size() == 0 {
			return false
		}
	}
	return true
}

func CheckInstalledSchemas() (int, int, error) {
	sdir, err := findSteamDir()
	if err != nil || sdir == "" {
		return 0, 0, fmt.Errorf("Steam directory could not be located")
	}
	appIDs, err := findInstalledAppIDs(sdir)
	if err != nil {
		return 0, 0, err
	}
	statsDir := filepath.Join(sdir, "appcache", "stats")
	missing := 0
	for _, appID := range appIDs {
		path := filepath.Join(statsDir, fmt.Sprintf("UserGameStatsSchema_%d.bin", appID))
		fi, statErr := os.Stat(path)
		if statErr != nil || fi.IsDir() || fi.Size() == 0 {
			missing++
		}
	}
	return len(appIDs), missing, nil
}

func (s *Status) addIssue(message string) {
	message = config.RedactSecrets(message)
	for _, existing := range s.Issues {
		if existing == message {
			return
		}
	}
	s.Issues = append(s.Issues, message)
}

func (s *Status) addWarning(message string) {
	message = config.RedactSecrets(message)
	for _, existing := range s.Warnings {
		if existing == message {
			return
		}
	}
	s.Warnings = append(s.Warnings, message)
}

func collectAppIDs(appID int, dlcIDs []int) []int {
	seen := make(map[int]bool)
	ids := make([]int, 0, len(dlcIDs)+1)
	add := func(id int) {
		if id > 0 && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	add(appID)
	for _, id := range dlcIDs {
		add(id)
	}
	return ids
}

func checkCloudEnabledInSLSConfig() error {
	data, err := os.ReadFile(filepath.Join(paths.ConfigHome(), "SLSsteam/config.yaml"))
	if err != nil {
		return fmt.Errorf("SLSsteam config.yaml not found; cloud save state is unverified")
	}
	mgr := install.ParseSLSConfig(string(data))
	value, ok := mgr.GetScalar("DisableCloud")
	if ok && strings.EqualFold(strings.TrimSpace(value), "yes") {
		return fmt.Errorf("SLSsteam config has DisableCloud: yes; cloud saves are disabled")
	}
	return nil
}

func checkCloudHook() error {
	for _, hook := range []string{
		filepath.Join(paths.CloudRedirectInstallDir(), "x86_64/cloud_redirect.so"),
		filepath.Join(paths.CloudRedirectInstallDir(), "cloud_redirect.so"),
	} {
		fi, err := os.Stat(hook)
		if err != nil || fi.IsDir() {
			continue
		}

		sdir, err := findSteamDir()
		if err != nil || sdir == "" {
			return nil
		}
		targetArch := detectSteamArch(sdir)
		arch, err := detectElfClass(hook)
		if err != nil {
			return nil
		}
		if (targetArch == "x86_64" && arch == 32) || (targetArch == "i686" && arch == 64) {
			return fmt.Errorf("CloudRedirect hook architecture mismatch (ELF %d-bit on %s Steam)", arch, targetArch)
		}
		return nil
	}
	return fmt.Errorf("CloudRedirect hook is not installed")
}
