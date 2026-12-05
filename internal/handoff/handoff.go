package handoff

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"stm/internal/appstate"
	"stm/internal/assurance"
	"stm/internal/config"
	"stm/internal/depotplan"
	"stm/internal/install"
	"stm/internal/metadata"
	"stm/internal/nativeplugins"
	"stm/internal/paths"
	"stm/internal/slsapi"
	"stm/internal/steam"
)

var (
	fetchHubcapAppStatus = metadata.FetchHubcapAppStatus
	fetchHubcapContents  = metadata.FetchHubcapManifestContents
	checkHubcapSnapshot  = metadata.CheckHubcapUpdate
	fetchHubcapPackage   = func(appID int, apiKey string, ignoreBudget bool) (*metadata.HubcapPackage, error) {
		if ignoreBudget {
			return metadata.FetchHubcapPackageIgnoringBudget(appID, apiKey)
		}
		return metadata.FetchHubcapPackage(appID, apiKey)
	}
	fetchLuaToolsManifest = func(appID int, ignoreBudget bool) (*metadata.LuaToolsManifest, error) {
		if ignoreBudget {
			return metadata.FetchLuaToolsManifestIgnoringBudget(appID)
		}
		return metadata.FetchLuaToolsManifest(appID)
	}
	fetchRyuuManifest = func(appID int, ignoreBudget bool) (*metadata.LuaToolsManifest, error) {
		if ignoreBudget {
			return metadata.FetchRyuuManifestIgnoringBudget(appID)
		}
		return metadata.FetchRyuuManifest(appID)
	}
	fetchMRC            = metadata.FetchMRC
	deployNativePlugins = nativeplugins.EnsureDeployedWithChanges
	checkSaves          = assurance.CheckSaves
	ensureAchievements  = assurance.EnsureAchievements
	steamRunning        = steam.IsSteamRunning
	reloadLua           = slsapi.ReloadLua
	installApp          = slsapi.InstallApp
	retryInstall        = slsapi.RetrySendCommandAsync

	acfStateFlagsRe      = regexp.MustCompile(`"StateFlags"\s+"(\d+)"`)
	acfSizeOnDiskRe      = regexp.MustCompile(`"SizeOnDisk"\s+"(\d+)"`)
	acfBytesToDownloadRe = regexp.MustCompile(`"BytesToDownload"\s+"(\d+)"`)
)

type phaseTimer struct {
	file *os.File
	last time.Time
}

func newPhaseTimer() *phaseTimer {
	if os.Getenv("STM_HANDOFF_TIMING") == "" {
		return nil
	}
	file, err := os.OpenFile(filepath.Join(os.TempDir(), "stm-handoff-timing.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return nil
	}
	return &phaseTimer{file: file, last: time.Now()}
}

func (t *phaseTimer) mark(name string) {
	if t == nil || t.file == nil {
		return
	}
	now := time.Now()
	_, _ = fmt.Fprintf(t.file, "%s %-24s %s\n", now.Format(time.RFC3339Nano), name, now.Sub(t.last).Round(time.Millisecond))
	t.last = now
}

func (t *phaseTimer) close() {
	if t == nil || t.file == nil {
		return
	}
	_ = t.file.Close()
}

// HandoffOptions configures the handoff operation for an application.
type HandoffOptions struct {
	AppID                  int
	AppName                string
	DLCAppIDs              []int
	DLCDetails             map[int]string
	DepotKeys              map[int]string
	ManifestIDs            map[int]string
	AppTokens              map[int]string
	LibraryIndex           int
	AutoInstall            bool
	ConfigPath             string
	ImportSource           string
	PinnedManifests        map[int]string
	PreservePins           bool
	LocalManifestFiles     map[int][]byte
	SelectedDepots         map[int]bool
	BlacklistedDepots      []int
	SelectionAuthoritative bool
	PreserveUnlistedDLCs   bool
	IgnoreMetadataBudget   bool
	NoProviderPreflight    bool
	HubcapMode             string
	RyuuBranch             string
	MetadataPriority       string
	OwnedAppIDs            map[int]bool
}

// HandoffResult contains the outcome of the handoff operation.
type HandoffResult struct {
	AppID             int            `json:"appid"`
	AppName           string         `json:"app_name"`
	DLCAppIDs         []int          `json:"dlc_app_ids,omitempty"`
	DLCSources        map[string]int `json:"dlc_sources,omitempty"`
	DLCsAdded         int            `json:"dlcs_added"`
	KeysAdded         int            `json:"keys_added"`
	ManifestsAdded    int            `json:"manifests_added"`
	ManifestsSeeded   int            `json:"manifests_seeded"`
	MRCsResolved      int            `json:"mrcs_resolved"`
	PluginsDeployed   int            `json:"plugins_deployed"`
	PluginsChanged    int            `json:"plugins_changed,omitempty"`
	HubcapStatus      string         `json:"hubcap_status,omitempty"`
	LuaToolsStatus    string         `json:"luatools_status,omitempty"`
	RyuuStatus        string         `json:"ryuu_status,omitempty"`
	MetadataPriority  string         `json:"metadata_priority,omitempty"`
	MetadataFallback  string         `json:"metadata_fallback,omitempty"`
	MetadataWarning   string         `json:"metadata_warning,omitempty"`
	MissingDepots     []int          `json:"missing_depots,omitempty"`
	SavesReady        bool           `json:"saves_ready"`
	AchievementsReady bool           `json:"achievements_ready"`
	AchievementSkips  map[int]string `json:"achievement_skips,omitempty"`
	AssuranceIssues   []string       `json:"assurance_issues,omitempty"`
	ConfigSaved       bool           `json:"config_saved"`
	PipeSent          bool           `json:"pipe_sent"`
	AutoInstall       bool           `json:"auto_install"`
	LibraryIndex      int            `json:"library_index"`
}

// IgnoreMetadataBudgetFromEnv reports whether the local metadata budget should be ignored.
func IgnoreMetadataBudgetFromEnv() bool {
	return os.Getenv("STM_METADATA_IGNORE_BUDGET") != ""
}

// ResolveConfigFile finds or creates the primary SLSsteam config.yaml.
func ResolveConfigFile(customPath ...string) (string, error) {
	if len(customPath) > 0 && customPath[0] != "" {
		return customPath[0], nil
	}

	configDir := slsapi.ResolveSLSConfigDir()

	if _, err := os.Stat(configDir); os.IsNotExist(err) {
		if err := os.MkdirAll(configDir, 0755); err != nil {
			return "", fmt.Errorf("failed creating SLSsteam directory %s: %w", configDir, err)
		}
	}

	cfgPath := filepath.Join(configDir, "config.yaml")
	if _, err := os.Stat(cfgPath); os.IsNotExist(err) {
		mgr := install.ParseSLSConfig("")
		mgr.SetScalar("API", "yes")
		mgr.SetScalar("DisableUpdates", "yes")
		mgr.SetScalar("Plugins", "no")
		mgr.SetScalar("DisableCloud", "no")
		if err := mgr.SaveWithBackup(cfgPath); err != nil {
			return "", fmt.Errorf("failed writing initial config.yaml: %w", err)
		}
	}

	return cfgPath, nil
}

// PerformHandoff registers a game in SLSsteam, caches depot metadata locally, and triggers native install if requested.
func PerformHandoff(opts HandoffOptions) (*HandoffResult, error) {
	timer := newPhaseTimer()
	defer timer.close()
	timer.mark("start")

	if opts.AppID <= 0 {
		return nil, fmt.Errorf("invalid app ID: %d", opts.AppID)
	}

	if opts.DepotKeys == nil {
		opts.DepotKeys = make(map[int]string)
	}
	if opts.ManifestIDs == nil {
		opts.ManifestIDs = make(map[int]string)
	}
	if opts.AppTokens == nil {
		opts.AppTokens = make(map[int]string)
	}
	filterBlacklistedDepots(&opts)
	storeDLCIDs := append([]int(nil), opts.DLCAppIDs...)
	if opts.SelectionAuthoritative {
		filterSelectedDepotMaps(&opts)
	}
	pinConflicts := applyPinnedManifests(&opts)

	CleanZeroDepotACF(opts.AppID)
	timer.mark("clean stale ACFs")

	cfgPath, err := ResolveConfigFile(opts.ConfigPath)
	if err != nil {
		return nil, err
	}
	timer.mark("resolve config")

	deployedPlugins, changedPlugins, err := deployNativePlugins()
	if err != nil {
		return nil, fmt.Errorf("failed deploying native download plugins: %w", err)
	}
	timer.mark("deploy plugins")

	metaRes := resolveDepotMetadata(&opts)
	timer.mark("depot metadata")
	manifestsSeeded := metaRes.manifestsSeeded
	luaDLCIDs := metaRes.luaDLCIDs
	metadataWarning := metaRes.warning
	missingDepots := missingSelectedDepots(&opts)
	config.RecordMetadataResolution(metaRes.priority, metaRes.fallback)
	if len(pinConflicts) > 0 {
		if metadataWarning != "" {
			metadataWarning += "; "
		}
		metadataWarning += strings.Join(pinConflicts, "; ")
	}

	content, err := os.ReadFile(cfgPath)
	if err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("failed reading config: %w", err)
	}

	mgr := install.ParseSLSConfig(string(content))
	catalog := metadata.ResolveDepotCatalog(opts.AppID)
	resetSourceDepotBlacklist(&opts, mgr, catalog)
	applyBlacklistedDepots(&opts, mgr)
	if opts.SelectionAuthoritative {
		pruneUnselectedContent(&opts, mgr, catalog)
	}
	mgr.EnsureStandardSchema()
	mgr.SetScalar("API", "yes")
	mgr.SetScalar("Plugins", "yes")
	mgr.SetScalar("DisableUpdates", "yes")
	mgr.SetScalar("DisableCloud", "no")

	dlcSources := mergeDLCSources(&opts, mgr, storeDLCIDs, luaDLCIDs)

	if !opts.OwnedAppIDs[opts.AppID] {
		mgr.AddAppID("AdditionalApps", opts.AppID)
	}

	dlcsAdded := 0
	for _, dlcID := range opts.DLCAppIDs {
		if dlcID > 0 && dlcID != opts.AppID && !opts.OwnedAppIDs[dlcID] && mgr.AddAppID("AdditionalApps", dlcID) {
			dlcsAdded++
		}
	}
	mgr.SyncUnlockedAppIDs()

	dlcNames := dlcDetailsFor(opts.AppID, opts.DLCAppIDs, opts.DLCDetails)
	for dlcID, name := range metadata.ResolveDLCNamesFromAppInfo(opts.DLCAppIDs) {
		if name != "" && strings.HasPrefix(dlcNames[dlcID], "App ") {
			dlcNames[dlcID] = name
		}
	}
	mgr.SetDLCData(opts.AppID, dlcNames)

	knownMRCs := mgr.GetMapEntries("MRCIds")
	mrcCh := make(chan map[string]string, 1)
	go func() { mrcCh <- resolveMRCIDs(opts.ManifestIDs, knownMRCs) }()

	for depotID, keyHex := range opts.DepotKeys {
		if depotID <= 0 || !validDepotKey(keyHex) {
			continue
		}
		mgr.SetMapEntry("DecryptionKeys", strconv.Itoa(depotID), keyHex)
		if depotID != opts.AppID {
			mgr.AddAppID("AdditionalDepots", depotID)
		}
	}
	for depotID, manifestGID := range opts.ManifestIDs {
		if depotID > 0 && manifestGID != "" {
			mgr.SetMapEntry("ManifestIds", strconv.Itoa(depotID), manifestGID)
		}
	}
	for appID, token := range opts.AppTokens {
		if appID > 0 && token != "" {
			mgr.SetMapEntry("AppTokens", strconv.Itoa(appID), token)
		}
	}

	keysAdded, manifestsAdded, err := saveDepotMetadata(opts.AppID, opts.AppName, opts.DepotKeys, opts.ManifestIDs)
	if err != nil {
		return nil, err
	}
	manifestsSeeded += seedLocalManifestFiles(&opts)
	timer.mark("save depot metadata")

	if err := mgr.SaveWithBackup(cfgPath); err != nil {
		return nil, fmt.Errorf("failed saving SLSsteam config: %w", err)
	}
	timer.mark("save config")

	unlockedIDs := []int{opts.AppID}
	for _, dlcID := range opts.DLCAppIDs {
		if dlcID > 0 {
			unlockedIDs = append(unlockedIDs, dlcID)
		}
	}
	if err := appstate.MarkUnlocked(unlockedIDs...); err != nil {
		return nil, fmt.Errorf("failed recording unlocked apps: %w", err)
	}
	timer.mark("save app state")

	achCh := make(chan assurance.AchievementStatus, 1)
	go func() { achCh <- ensureAchievements(opts.AppID, opts.DLCAppIDs) }()
	var saveCh chan assurance.SaveStatus
	if opts.AutoInstall {
		saveCh = make(chan assurance.SaveStatus, 1)
		go func() { saveCh <- checkSaves() }()
	}

	mrcs := <-mrcCh
	timer.mark("MRC lookups")
	manifestIDs := make([]string, 0, len(mrcs))
	for manifestID := range mrcs {
		manifestIDs = append(manifestIDs, manifestID)
	}
	sort.Strings(manifestIDs)
	for _, manifestID := range manifestIDs {
		mgr.SetMapEntry("MRCIds", manifestID, mrcs[manifestID])
	}
	if err := mgr.SaveWithBackup(cfgPath); err != nil {
		return nil, fmt.Errorf("failed saving SLSsteam MRC config: %w", err)
	}
	timer.mark("save MRC config")

	achievementStatus := <-achCh
	timer.mark("achievements")
	saveStatus := assurance.SaveStatus{}
	if opts.AutoInstall {
		saveStatus = <-saveCh
		timer.mark("saves")
	}

	assuranceIssues := append([]string{}, achievementStatus.Issues...)
	if opts.AutoInstall {
		assuranceIssues = append(assuranceIssues, saveStatus.Issues...)
		assuranceIssues = append(assuranceIssues, installPrerequisiteIssues(opts, mrcs, manifestsSeeded)...)
		if len(changedPlugins) > 0 && steamRunning() {
			assuranceIssues = append(assuranceIssues, "restart Steam to load updated native plugins before auto-install")
		}
	}

	pipeSent := false
	if opts.AutoInstall && len(assuranceIssues) == 0 && slsapi.IsPipeAvailable() {
		libraryIdx := opts.LibraryIndex
		if libraryIdx < 0 {
			libraryIdx = 0
		}
		if err := reloadLua(); err != nil {
			assuranceIssues = append(assuranceIssues, fmt.Sprintf("could not reload native plugins: %v", err))
		} else {
			command := fmt.Sprintf("install|%d|%d", opts.AppID, libraryIdx)
			err = installApp(opts.AppID, libraryIdx)
			pipeSent = (err == nil)
			if err != nil {
				retryInstall(command, 6, 2*time.Second)
			}
		}
	}
	timer.mark("pipe handoff")

	return &HandoffResult{
		AppID:             opts.AppID,
		AppName:           opts.AppName,
		DLCAppIDs:         append([]int(nil), opts.DLCAppIDs...),
		DLCSources:        dlcSources,
		DLCsAdded:         dlcsAdded,
		KeysAdded:         keysAdded,
		ManifestsAdded:    manifestsAdded,
		ManifestsSeeded:   manifestsSeeded,
		MRCsResolved:      len(mrcs),
		PluginsDeployed:   len(deployedPlugins),
		PluginsChanged:    len(changedPlugins),
		HubcapStatus:      metaRes.hubcapStatus,
		LuaToolsStatus:    metaRes.luaToolsStatus,
		RyuuStatus:        metaRes.ryuuStatus,
		MetadataPriority:  metaRes.priority,
		MetadataFallback:  metaRes.fallback,
		MetadataWarning:   metadataWarning,
		MissingDepots:     missingDepots,
		SavesReady:        !opts.AutoInstall || saveStatus.Ready,
		AchievementsReady: achievementStatus.Ready,
		AchievementSkips:  achievementStatus.Skipped,
		AssuranceIssues:   assuranceIssues,
		ConfigSaved:       true,
		PipeSent:          pipeSent,
		AutoInstall:       opts.AutoInstall,
		LibraryIndex:      opts.LibraryIndex,
	}, nil
}

// ExcludeFromCloud removes an app from SLSsteam's AdditionalApps list without
// removing its depots, keys, DLC entries, or managed library state. CloudRedirect
// on Linux only redirects apps listed in AdditionalApps, so this keeps owned or
// family-shared games on normal Steam Cloud.
func ExcludeFromCloud(appID int, customPath ...string) (bool, error) {
	removed, err := ExcludeFromCloudMany([]int{appID}, customPath...)
	return removed > 0, err
}

// ExcludeFromCloudMany removes several base AppIDs from AdditionalApps in
// config.yaml and luaappids.yaml. CloudRedirect reads both lists on Linux. DLC
// entries, depot metadata, and managed library state are preserved.
func ExcludeFromCloudMany(appIDs []int, customPath ...string) (int, error) {
	cfgPath, err := ResolveConfigFile(customPath...)
	if err != nil {
		return 0, err
	}
	content, err := os.ReadFile(cfgPath)
	if err != nil {
		return 0, fmt.Errorf("failed reading config: %w", err)
	}
	removedIDs := make(map[int]bool)
	removeFrom := func(path string, content []byte) error {
		mgr := install.ParseSLSConfig(string(content))
		changed := false
		for _, appID := range appIDs {
			if appID <= 0 {
				return fmt.Errorf("invalid app ID: %d", appID)
			}
			if mgr.RemoveAppID("AdditionalApps", appID) {
				changed = true
				removedIDs[appID] = true
			}
		}
		if !changed {
			return nil
		}
		if err := mgr.SaveWithBackup(path); err != nil {
			return fmt.Errorf("failed saving %s: %w", path, err)
		}
		return nil
	}

	if err := removeFrom(cfgPath, content); err != nil {
		return len(removedIDs), err
	}
	luaPath := filepath.Join(filepath.Dir(cfgPath), "luaappids.yaml")
	if luaContent, err := os.ReadFile(luaPath); err == nil {
		if err := removeFrom(luaPath, luaContent); err != nil {
			return len(removedIDs), err
		}
	} else if !os.IsNotExist(err) {
		return len(removedIDs), fmt.Errorf("failed reading %s: %w", luaPath, err)
	}
	return len(removedIDs), nil
}

// RemoveApp removes an application from SLSsteam's AdditionalApps list.
func RemoveApp(appID int, customPath ...string) error {
	if appID <= 0 {
		return fmt.Errorf("invalid app ID: %d", appID)
	}

	cfgPath, err := ResolveConfigFile(customPath...)
	if err != nil {
		return err
	}

	content, err := os.ReadFile(cfgPath)
	if err != nil {
		return fmt.Errorf("failed reading config: %w", err)
	}

	mgr := install.ParseSLSConfig(string(content))
	mgr.EnsureStandardSchema()
	removeAppConfigEntries(mgr, appID)

	if err := mgr.SaveWithBackup(cfgPath); err != nil {
		return err
	}
	if err := metadata.RemoveLuaDepotCatalog(appID); err != nil {
		return fmt.Errorf("failed removing cached depot catalog: %w", err)
	}
	if err := appstate.ForgetUnlocked(appID); err != nil {
		return err
	}

	if slsapi.IsPipeAvailable() {
		_ = slsapi.UninstallApp(appID)
	}

	return nil
}

func removeAppConfigEntries(mgr *install.SLSConfigManager, appID int) {
	managed := map[int]bool{appID: true}
	for dlcID := range mgr.GetDLCData(appID) {
		if dlcID > 0 {
			managed[dlcID] = true
		}
	}
	for _, depot := range metadata.ResolveDepotCatalog(appID) {
		if depot.ID > 0 && !depot.Shared {
			managed[depot.ID] = true
		}
	}

	manifestGIDs := make(map[string]bool)
	for depotID, manifestGID := range mgr.GetMapEntries("ManifestIds") {
		id, err := strconv.Atoi(depotID)
		if err == nil && managed[id] && manifestGID != "" {
			manifestGIDs[manifestGID] = true
		}
	}

	for id := range managed {
		key := strconv.Itoa(id)
		mgr.RemoveAppID("AdditionalApps", id)
		mgr.RemoveAppID("AppIds", id)
		mgr.RemoveAppID("AdditionalDepots", id)
		mgr.RemoveAppID("DepotBlacklist", id)
		mgr.RemoveMapEntry("ManifestIds", key)
		mgr.RemoveMapEntry("DecryptionKeys", key)
		mgr.RemoveMapEntry("AppTokens", key)
		mgr.RemoveMapEntry("GameTitles", key)
		mgr.RemoveMapEntry("LaunchOptions", key)
		mgr.RemoveMapEntry("SubscriptionTimestamps", key)
	}
	for manifestGID := range manifestGIDs {
		mgr.RemoveMapEntry("MRCIds", manifestGID)
	}
	mgr.SetDLCData(appID, nil)
}

// ListUnlockedApps returns all AppIDs registered under AdditionalApps in config.yaml.
// It does not create a config when none exists.
func ListUnlockedApps(customPath ...string) ([]int, error) {
	cfgPath := filepath.Join(slsapi.ResolveSLSConfigDir(), "config.yaml")
	if len(customPath) > 0 && customPath[0] != "" {
		cfgPath = customPath[0]
	}

	seen := make(map[int]bool)
	var result []int
	if content, err := os.ReadFile(cfgPath); err == nil {
		mgr := install.ParseSLSConfig(string(content))
		for _, id := range mgr.GetAppIDs("AdditionalApps") {
			if !seen[id] && id > 0 {
				seen[id] = true
				result = append(result, id)
			}
		}
	}

	return result, nil
}

func missingSelectedDepots(opts *HandoffOptions) []int {
	required := requiredSelectedDepots(opts)
	var missing []int
	for depotID := range required {
		if opts.DepotKeys[depotID] == "" || opts.ManifestIDs[depotID] == "" {
			missing = append(missing, depotID)
		}
	}
	sort.Ints(missing)
	return missing
}

func requiredSelectedDepots(opts *HandoffOptions) map[int]bool {
	required := make(map[int]bool)
	if opts.SelectedDepots != nil {
		for depotID, selected := range opts.SelectedDepots {
			if selected && depotID > 0 {
				required[depotID] = true
			}
		}
		return required
	}

	keys := make(map[int]depotplan.Value, len(opts.DepotKeys))
	manifests := make(map[int]depotplan.Value, len(opts.ManifestIDs))
	for id, key := range opts.DepotKeys {
		if id > 0 && strings.TrimSpace(key) != "" {
			keys[id] = depotplan.Value{Value: key, Source: depotplan.SourceConfig}
		}
	}
	for id, manifest := range opts.ManifestIDs {
		if id > 0 && strings.TrimSpace(manifest) != "" {
			manifests[id] = depotplan.Value{Value: manifest, Source: depotplan.SourceConfig}
		}
	}
	blacklisted := make(map[int]bool, len(opts.BlacklistedDepots))
	for _, id := range opts.BlacklistedDepots {
		if id > 0 {
			blacklisted[id] = true
		}
	}
	configPath := filepath.Join(slsapi.ResolveSLSConfigDir(), "config.yaml")
	if data, err := os.ReadFile(configPath); err == nil {
		mgr := install.ParseSLSConfig(string(data))
		for _, id := range mgr.GetAppIDs("DepotBlacklist") {
			if id > 0 {
				blacklisted[id] = true
			}
		}
	}
	plan := depotplan.Build(opts.AppID, metadata.ResolveDepotCatalog(opts.AppID), runtime.GOOS, keys, manifests, blacklisted)
	for depotID, selected := range plan.Selected {
		if selected {
			required[depotID] = true
		}
	}
	return required
}

func metadataCoversSelectedDepots(opts *HandoffOptions) bool {
	required := requiredSelectedDepots(opts)
	if len(required) == 0 {
		return len(opts.DepotKeys) > 0 && len(opts.ManifestIDs) > 0
	}
	for depotID := range required {
		if opts.DepotKeys[depotID] == "" || opts.ManifestIDs[depotID] == "" {
			return false
		}
	}
	return true
}

func steamAppsDirs() []string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		home = os.Getenv("HOME")
	}

	dirs := make([]string, 0, 5)
	if configured := os.Getenv("STEAM_DIR"); configured != "" {
		dirs = append(dirs, filepath.Join(configured, "steamapps"))
	}
	if found, err := steam.FindSteamDir(); err == nil && found != "" {
		dirs = append(dirs, filepath.Join(found, "steamapps"))
	}
	dirs = append(dirs,
		filepath.Join(paths.DataHome(), "Steam", "steamapps"),
		filepath.Join(home, ".local", "share", "Steam", "steamapps"),
		filepath.Join(home, ".steam", "steam", "steamapps"),
		filepath.Join(home, ".steam", "debian-installation", "steamapps"),
		filepath.Join(home, ".var", "app", "com.valvesoftware.Steam", "data", "Steam", "steamapps"),
	)

	seen := make(map[string]bool, len(dirs))
	result := make([]string, 0, len(dirs))
	for _, dir := range dirs {
		if dir == "" || seen[dir] {
			continue
		}
		seen[dir] = true
		result = append(result, dir)
	}
	return result
}

func zeroDepotACFContent(content string) bool {
	return acfNumber(content, acfStateFlagsRe) == 4 &&
		acfNumber(content, acfSizeOnDiskRe) == 0 &&
		acfNumber(content, acfBytesToDownloadRe) == 0
}

// CleanZeroDepotACF removes stale or corrupt appmanifest_<appid>.acf files that have 0 mounted depots
// or SizeOnDisk: 0 when the game was fake-installed.
func CleanZeroDepotACF(appID int) bool {
	if appID <= 0 {
		return false
	}
	acfName := fmt.Sprintf("appmanifest_%d.acf", appID)
	cleaned := false

	for _, dir := range steamAppsDirs() {
		acfPath := filepath.Join(dir, acfName)
		data, err := os.ReadFile(acfPath)
		if err == nil && zeroDepotACFContent(string(data)) {
			_ = os.Remove(acfPath)
			cleaned = true
		}
		dlDir := filepath.Join(dir, "downloading", strconv.Itoa(appID))
		if fi, err := os.Stat(dlDir); err == nil && fi.IsDir() {
			entries, _ := os.ReadDir(dlDir)
			if len(entries) == 0 {
				_ = os.RemoveAll(dlDir)
			}
		}
	}
	return cleaned
}

// NativeInstallStatus reports whether Steam turned an install command into a real download.
type NativeInstallStatus struct {
	Started         bool
	Complete        bool
	Detail          string
	BytesToDownload int64
	SizeOnDisk      int64
}

// WaitForNativeInstall polls briefly after an install command. A zero-depot
// install or a subscription/configuration rejection is returned as an error so
// callers cannot report success for an unlock-only install.
func WaitForNativeInstall(appID int, timeout time.Duration) (*NativeInstallStatus, error) {
	status := &NativeInstallStatus{Detail: "queued"}
	if appID <= 0 {
		return status, fmt.Errorf("invalid app ID: %d", appID)
	}

	logOffsets := map[string]int64{}
	for _, logPath := range []string{slsLogPath(), contentLogPath()} {
		offset := int64(0)
		if info, err := os.Stat(logPath); err == nil {
			offset = info.Size()
		}
		logOffsets[logPath] = offset
	}

	deadline := time.Now().Add(timeout)
	for {
		next, err := inspectNativeInstall(appID, logOffsets, true)
		if next != nil {
			status = next
		}
		if err != nil {
			return status, err
		}
		if status.Started || !time.Now().Before(deadline) {
			return status, nil
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// InstallStatus inspects Steam ACF and log state once without waiting.
func InstallStatus(appID int) (*NativeInstallStatus, error) {
	if appID <= 0 {
		return &NativeInstallStatus{Detail: "unknown"}, fmt.Errorf("invalid app ID: %d", appID)
	}

	logOffsets := map[string]int64{}
	const tailBytes = int64(1 << 20)
	for _, logPath := range []string{slsLogPath(), contentLogPath()} {
		offset := int64(0)
		if info, err := os.Stat(logPath); err == nil && info.Size() > tailBytes {
			offset = info.Size() - tailBytes
		}
		logOffsets[logPath] = offset
	}
	return inspectNativeInstall(appID, logOffsets, false)
}

func inspectNativeInstall(appID int, logOffsets map[string]int64, allowCorrelatedLogFailures bool) (*NativeInstallStatus, error) {
	status := &NativeInstallStatus{Detail: "queued"}

	for _, dir := range steamAppsDirs() {
		acfPath := filepath.Join(dir, fmt.Sprintf("appmanifest_%d.acf", appID))
		data, err := os.ReadFile(acfPath)
		if err != nil {
			continue
		}
		content := string(data)
		stateFlags := acfNumber(content, acfStateFlagsRe)
		sizeOnDisk := acfNumber(content, acfSizeOnDiskRe)
		bytesToDownload := acfNumber(content, acfBytesToDownloadRe)
		status.BytesToDownload = bytesToDownload
		status.SizeOnDisk = sizeOnDisk

		if stateFlags == 4 && sizeOnDisk == 0 && bytesToDownload == 0 {
			return status, fmt.Errorf("Steam created a zero-depot install for AppID %d; no files will download", appID)
		}
		if bytesToDownload > 0 || sizeOnDisk > 0 {
			status.Started = true
		}
		if stateFlags == 4 && sizeOnDisk > 0 {
			status.Started = true
			status.Complete = true
			status.Detail = "installed"
			return status, nil
		}
	}

	if err := scanInstallFailureLogs(appID, logOffsets, allowCorrelatedLogFailures); err != nil {
		return status, err
	}
	if status.Started {
		status.Detail = "downloading"
	}
	return status, nil
}

func acfNumber(content string, re *regexp.Regexp) int64 {
	match := re.FindStringSubmatch(content)
	if len(match) < 2 {
		return 0
	}
	value, err := strconv.ParseInt(match[1], 10, 64)
	if err != nil {
		return 0
	}
	return value
}

func scanInstallFailureLogs(appID int, offsets map[string]int64, allowCorrelatedFailures bool) error {
	id := strconv.Itoa(appID)
	explicitPatterns := []*regexp.Regexp{
		regexp.MustCompile(`Failed installing AppID ` + id),
		regexp.MustCompile(`AppID ` + id + ` update canceled : (?:No subscription|Missing configuration|Connection timeout|Failed downloading .* manifests)`),
		regexp.MustCompile(`AppID ` + id + ` (?:has no changes, 0 active:|finished update, 0 mounted depots)`),
	}
	correlatedPatterns := []*regexp.Regexp{
		regexp.MustCompile(`manifest request received 401`),
		regexp.MustCompile(`MRC providers failed for manifest`),
	}
	identifiers := appLogIdentifiers(appID)

	for logPath, offset := range offsets {
		info, err := os.Stat(logPath)
		if err != nil || info.Size() <= offset {
			continue
		}
		f, err := os.Open(logPath)
		if err != nil {
			continue
		}
		_, _ = f.Seek(offset, io.SeekStart)
		data, err := io.ReadAll(io.LimitReader(f, 1<<20))
		_ = f.Close()
		offsets[logPath] = info.Size()
		if err != nil {
			continue
		}

		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			for _, pattern := range explicitPatterns {
				if match := pattern.FindString(line); match != "" {
					return fmt.Errorf("Native install failed for AppID %d: %s", appID, match)
				}
			}
			if !allowCorrelatedFailures || !lineMentionsApp(line, id, identifiers) {
				continue
			}
			for _, pattern := range correlatedPatterns {
				if match := pattern.FindString(line); match != "" {
					message := fmt.Sprintf("Native install failed for AppID %d: %s", appID, match)
					if strings.Contains(match, "401") {
						message += " (manifest access denied; an app token may be required — import a Luie file or retry with lua.tools metadata)"
					}
					return fmt.Errorf("%s", message)
				}
			}
		}
	}
	return nil
}

func lineMentionsApp(line, appID string, identifiers map[string]bool) bool {
	if strings.Contains(line, "AppID "+appID) {
		return true
	}
	for identifier := range identifiers {
		if identifier != appID && strings.Contains(line, identifier) {
			return true
		}
	}
	return false
}

func appLogIdentifiers(appID int) map[string]bool {
	identifiers := map[string]bool{strconv.Itoa(appID): true}
	acfDepotRe := regexp.MustCompile(`"(\d+)"\s*\{`)
	acfManifestRe := regexp.MustCompile(`"manifest"\s+"(\d+)"`)

	for _, dir := range steamAppsDirs() {
		data, err := os.ReadFile(filepath.Join(dir, fmt.Sprintf("appmanifest_%d.acf", appID)))
		if err != nil {
			continue
		}
		for _, match := range acfDepotRe.FindAllStringSubmatch(string(data), -1) {
			if len(match) > 1 {
				identifiers[match[1]] = true
			}
		}
		for _, match := range acfManifestRe.FindAllStringSubmatch(string(data), -1) {
			if len(match) > 1 {
				identifiers[match[1]] = true
			}
		}
	}
	return identifiers
}

func slsLogPath() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		home = os.Getenv("HOME")
	}
	return filepath.Join(home, ".SLSsteam.log")
}

func contentLogPath() string {
	if configured := os.Getenv("STEAM_DIR"); configured != "" {
		return filepath.Join(configured, "logs", "content_log.txt")
	}
	if found, err := steam.FindSteamDir(); err == nil && found != "" {
		return filepath.Join(found, "logs", "content_log.txt")
	}
	return filepath.Join(paths.DataHome(), "Steam", "logs", "content_log.txt")
}

func hasDepotManifest(depotID int, manifestGID string) bool {
	manifestName := fmt.Sprintf("%d_%s.manifest", depotID, manifestGID)
	for _, dir := range depotCacheDirs() {
		p := filepath.Join(dir, manifestName)
		if fi, err := os.Stat(p); err == nil && fi.Size() > 0 {
			return true
		}
	}
	return false
}

func copyLocalManifests(manifestIDs map[int]string) int {
	home, err := os.UserHomeDir()
	if err != nil {
		return 0
	}

	configManifests := filepath.Join(paths.ConfigHome(), "SLSsteam", "manifests")
	dataSteam := filepath.Join(paths.DataHome(), "Steam", "depotcache")
	searchDirs := []string{
		configManifests,
		filepath.Join(paths.SLSsteamInstallDir(), "manifests"),
		dataSteam,
		filepath.Join(home, ".local", "share", "Steam", "depotcache"),
		filepath.Join(home, ".steam", "steam", "depotcache"),
	}

	targetDirs := []string{
		dataSteam,
		filepath.Join(home, ".local", "share", "Steam", "depotcache"),
		filepath.Join(home, ".steam", "steam", "depotcache"),
		configManifests,
	}

	copied := 0
	for depotID, manifestGID := range manifestIDs {
		manifestName := fmt.Sprintf("%d_%s.manifest", depotID, manifestGID)
		var sourceData []byte

		for _, sDir := range searchDirs {
			sPath := filepath.Join(sDir, manifestName)
			if data, err := os.ReadFile(sPath); err == nil && len(data) > 0 {
				sourceData = data
				break
			}
		}

		if len(sourceData) > 0 {
			for _, tDir := range targetDirs {
				if fi, err := os.Stat(filepath.Dir(tDir)); err == nil && fi.IsDir() {
					_ = os.MkdirAll(tDir, 0755)
					tPath := filepath.Join(tDir, manifestName)
					if _, err := os.Stat(tPath); os.IsNotExist(err) {
						if err := os.WriteFile(tPath, sourceData, 0644); err == nil {
							copied++
						}
					}
				}
			}
		}
	}
	return copied
}

func applyPinnedManifests(opts *HandoffOptions) []string {
	if !opts.PreservePins || len(opts.PinnedManifests) == 0 {
		return nil
	}

	depotIDs := make([]int, 0, len(opts.PinnedManifests))
	for depotID := range opts.PinnedManifests {
		if depotID > 0 {
			depotIDs = append(depotIDs, depotID)
		}
	}
	sort.Ints(depotIDs)

	conflicts := make([]string, 0)
	for _, depotID := range depotIDs {
		manifestGID := strings.TrimSpace(opts.PinnedManifests[depotID])
		if manifestGID == "" {
			continue
		}
		if existing := opts.ManifestIDs[depotID]; existing != "" && existing != manifestGID {
			conflicts = append(conflicts, fmt.Sprintf(
				"depot %d: imported manifest %s overrides existing manifest %s", depotID, manifestGID, existing,
			))
		}
		opts.ManifestIDs[depotID] = manifestGID
	}
	return conflicts
}

func seedLocalManifestFiles(opts *HandoffOptions) int {
	if !opts.PreservePins || len(opts.LocalManifestFiles) == 0 {
		return 0
	}

	seeded := 0
	for depotID, data := range opts.LocalManifestFiles {
		if depotID <= 0 || len(data) == 0 {
			continue
		}
		manifestGID := opts.PinnedManifests[depotID]
		if manifestGID == "" {
			manifestGID = opts.ManifestIDs[depotID]
		}
		if manifestGID == "" {
			continue
		}
		seeded += saveManifestToDepotCache(depotID, manifestGID, data)
	}
	return seeded
}

func mergeDepotMetadata(keys, manifests, foundKeys, foundManifests map[int]string) {
	for depotID, key := range foundKeys {
		if keys[depotID] == "" && key != "" {
			keys[depotID] = key
		}
	}
	for depotID, manifestID := range foundManifests {
		if manifests[depotID] == "" && manifestID != "" {
			manifests[depotID] = manifestID
		}
	}
}

func cloneIntStringMap(src map[int]string) map[int]string {
	clone := make(map[int]string, len(src))
	for key, value := range src {
		clone[key] = value
	}
	return clone
}

func dlcDetailsFor(parentID int, appIDs []int, names map[int]string) map[int]string {
	details := make(map[int]string, len(appIDs))
	seen := make(map[int]bool, len(appIDs))
	for _, appID := range appIDs {
		if appID <= 0 || appID == parentID || seen[appID] {
			continue
		}
		seen[appID] = true
		name := strings.TrimSpace(names[appID])
		if name == "" {
			name = fmt.Sprintf("App %d", appID)
		}
		details[appID] = name
	}
	return details
}

func mergeDLCSources(opts *HandoffOptions, mgr *install.SLSConfigManager, storeIDs, luaIDs []int) map[string]int {
	if opts.SelectionAuthoritative && !opts.PreserveUnlistedDLCs {
		names := cloneIntStringMap(opts.DLCDetails)
		ids := make([]int, 0, len(opts.DLCAppIDs))
		seen := make(map[int]bool, len(opts.DLCAppIDs))
		for _, id := range opts.DLCAppIDs {
			if id <= 0 || id == opts.AppID || seen[id] {
				continue
			}
			seen[id] = true
			ids = append(ids, id)
			if metadata.IsPlaceholderDLCName(id, names[id]) {
				if name := strings.TrimSpace(metadata.ResolveAppName(id)); name != "" {
					names[id] = name
				}
			}
		}
		sort.Ints(ids)
		opts.DLCAppIDs = ids
		opts.DLCDetails = names
		return map[string]int{"store": len(ids), "lua": 0, "config": 0, "state": 0, "final": len(ids)}
	}

	configured := mgr.GetDLCData(opts.AppID)
	stateIDs := []int{}
	if record, ok, err := appstate.Get(opts.AppID); err == nil && ok {
		for _, id := range record.Achievements.CheckedAppIDs {
			if id > 0 && id != opts.AppID {
				stateIDs = append(stateIDs, id)
			}
		}
	}

	storeSet := make(map[int]bool, len(storeIDs))
	for _, id := range storeIDs {
		if id > 0 && id != opts.AppID {
			storeSet[id] = true
		}
	}
	luaUnique := 0
	luaSet := make(map[int]bool, len(luaIDs))
	for _, id := range luaIDs {
		if id <= 0 || id == opts.AppID || storeSet[id] || luaSet[id] {
			continue
		}
		luaSet[id] = true
		luaUnique++
	}

	names := cloneIntStringMap(opts.DLCDetails)
	seen := make(map[int]bool, len(storeIDs)+len(luaIDs)+len(configured)+len(stateIDs))
	ids := make([]int, 0, len(seen))
	add := func(id int, name string) {
		if id <= 0 || id == opts.AppID {
			return
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
		name = strings.TrimSpace(name)
		if metadata.IsPlaceholderDLCName(id, names[id]) && !metadata.IsPlaceholderDLCName(id, name) {
			names[id] = name
		}
	}
	for _, id := range storeIDs {
		add(id, names[id])
	}
	for _, id := range luaIDs {
		add(id, names[id])
	}
	for id, name := range configured {
		add(id, name)
	}
	for _, id := range stateIDs {
		add(id, configured[id])
	}

	sort.Ints(ids)
	opts.DLCAppIDs = ids
	opts.DLCDetails = names
	return map[string]int{
		"store":  len(storeSet),
		"lua":    luaUnique,
		"config": len(configured),
		"state":  len(stateIDs),
		"final":  len(ids),
	}
}

func depotCacheDirs() []string {
	dirs := make([]string, 0, 7)
	add := func(dir string) {
		for _, existing := range dirs {
			if existing == dir {
				return
			}
		}
		dirs = append(dirs, dir)
	}

	if steamDir, err := steam.FindSteamDir(); err == nil && steamDir != "" {
		add(filepath.Join(steamDir, "depotcache"))
	}
	add(filepath.Join(paths.DataHome(), "Steam", "depotcache"))
	if home, err := os.UserHomeDir(); err == nil {
		add(filepath.Join(home, ".local", "share", "Steam", "depotcache"))
		add(filepath.Join(home, ".steam", "steam", "depotcache"))
		add(filepath.Join(home, ".steam", "debian-installation", "depotcache"))
		add(filepath.Join(home, ".var", "app", "com.valvesoftware.Steam", "data", "Steam", "depotcache"))
		add(filepath.Join(paths.ConfigHome(), "SLSsteam", "manifests"))
	}
	return dirs
}

func preseedDepotCache() {
	for _, dir := range depotCacheDirs() {
		if info, err := os.Stat(filepath.Dir(dir)); err == nil && info.IsDir() {
			_ = os.MkdirAll(dir, 0755)
		}
	}
}

func saveManifestToDepotCache(depotID int, manifestGID string, data []byte) int {
	if depotID <= 0 || manifestGID == "" || len(data) == 0 {
		return 0
	}

	manifestName := fmt.Sprintf("%d_%s.manifest", depotID, manifestGID)
	written := 0
	for _, dir := range depotCacheDirs() {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			if err := os.WriteFile(filepath.Join(dir, manifestName), data, 0644); err == nil {
				written++
			}
		}
	}
	return written
}

// SaveManifestToDepotCache writes a generated manifest into the local Steam
// depot cache directories.
func SaveManifestToDepotCache(depotID int, manifestGID string, data []byte) int {
	return saveManifestToDepotCache(depotID, manifestGID, data)
}
