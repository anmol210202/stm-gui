package handoff

import (
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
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

func resolveLuaToolsMetadata(opts *HandoffOptions) string {
	return resolveProviderLuaMetadata(opts, "lua.tools", fetchLuaToolsManifest)
}

func resolveRyuuMetadata(opts *HandoffOptions) string {
	if strings.TrimSpace(opts.RyuuBranch) != "" {
		manifest, err := metadata.FetchRyuuManifestBranch(opts.AppID, opts.RyuuBranch, opts.IgnoreMetadataBudget)
		if err != nil {
			return fmt.Sprintf("Ryuu metadata unavailable: %v", err)
		}
		return applyProviderManifest(opts, manifest)
	}
	return resolveProviderLuaMetadata(opts, "Ryuu", fetchRyuuManifest)
}

func resolveProviderLuaMetadata(opts *HandoffOptions, label string, fetch func(int, bool) (*metadata.LuaToolsManifest, error)) string {
	manifest, err := fetch(opts.AppID, opts.IgnoreMetadataBudget)
	if err != nil {
		return fmt.Sprintf("%s metadata unavailable: %v", label, err)
	}
	return applyProviderManifest(opts, manifest)
}

func applyProviderManifest(opts *HandoffOptions, manifest *metadata.LuaToolsManifest) string {
	if manifest == nil {
		return ""
	}
	warning := manifest.Warning

	mergeDepotMetadata(opts.DepotKeys, opts.ManifestIDs, manifest.DepotKeys, manifest.ManifestIDs)
	for appID, token := range manifest.AppTokens {
		if opts.AppTokens[appID] == "" {
			opts.AppTokens[appID] = token
		}
	}

	known := make(map[int]bool, len(opts.DLCAppIDs))
	for _, appID := range opts.DLCAppIDs {
		known[appID] = true
	}
	for _, appID := range manifest.ExtraAppIDs {
		if !known[appID] {
			known[appID] = true
			opts.DLCAppIDs = append(opts.DLCAppIDs, appID)
		}
	}
	for appID, name := range manifest.ExtraAppNames {
		if known[appID] && metadata.IsPlaceholderDLCName(appID, opts.DLCDetails[appID]) {
			opts.DLCDetails[appID] = name
		}
	}
	return warning
}

func resolveMRCIDs(manifestIDs map[int]string, known map[string]string) map[string]string {
	resolved := make(map[string]string)
	seen := make(map[string]bool)
	manifests := make([]string, 0, len(manifestIDs))

	for _, manifestID := range manifestIDs {
		manifestID = strings.TrimSpace(manifestID)
		if manifestID == "" || seen[manifestID] {
			continue
		}
		seen[manifestID] = true
		if code := strings.TrimSpace(known[manifestID]); code != "" && code != manifestID {
			resolved[manifestID] = code
			continue
		}
		manifests = append(manifests, manifestID)
	}
	sort.Strings(manifests)

	const maxWorkers = 4
	workers := maxWorkers
	if len(manifests) < workers {
		workers = len(manifests)
	}
	if workers == 0 {
		return resolved
	}

	jobs := make(chan string)
	var mu sync.Mutex
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for manifestID := range jobs {
				code, err := fetchMRC(manifestID)
				if err != nil || code == "" {
					continue
				}
				mu.Lock()
				resolved[manifestID] = code
				mu.Unlock()
			}
		}()
	}
	for _, manifestID := range manifests {
		jobs <- manifestID
	}
	close(jobs)
	wg.Wait()
	return resolved
}

func validDepotKey(keyHex string) bool {
	if len(keyHex) != 64 {
		return false
	}
	_, err := hex.DecodeString(keyHex)
	return err == nil
}

func saveDepotMetadata(appID int, appName string, depotKeys, manifestIDs map[int]string) (int, int, error) {
	ks, err := metadata.LoadKeyStore()
	if err != nil {
		return 0, 0, fmt.Errorf("failed loading depot key store: %w", err)
	}

	keysAdded := 0
	for depotID, keyHex := range depotKeys {
		if depotID <= 0 || !validDepotKey(keyHex) {
			continue
		}
		if _, exists := ks.GetDepotKey(depotID); !exists {
			keysAdded++
		}
		ks.SetDepotKey(depotID, keyHex)
	}

	manifestsAdded := 0
	for depotID, manifestGID := range manifestIDs {
		if depotID <= 0 || manifestGID == "" {
			continue
		}
		if _, exists := ks.GetManifestID(depotID); !exists {
			manifestsAdded++
		}
		ks.SetManifestID(depotID, manifestGID)
	}

	if appName != "" {
		ks.SetAppName(appID, appName)
	}

	if err := ks.Save(); err != nil {
		return 0, 0, fmt.Errorf("failed saving depot key store: %w", err)
	}
	return keysAdded, manifestsAdded, nil
}

type depotMetadataResult struct {
	manifestsSeeded int
	hubcapStatus    string
	luaToolsStatus  string
	ryuuStatus      string
	priority        string
	fallback        string
	warning         string
	luaDLCIDs       []int
}

func resolveDepotMetadata(opts *HandoffOptions) depotMetadataResult {
	res := depotMetadataResult{priority: config.ResolveMetadataPriority(opts.MetadataPriority)}
	order := config.MetadataProviderOrder(res.priority)

	var hubcapPkg *metadata.HubcapPackage
	var skipped []string
	covered := false
	for idx, provider := range order {
		var status string
		var ready bool
		var reason string
		switch provider {
		case config.MetadataPriorityHubcap:
			status, ready, reason, hubcapPkg = applyHubcapMetadata(opts)
			res.hubcapStatus = status
		case config.MetadataPriorityLuaTools:
			var dlcIDs []int
			status, ready, reason, dlcIDs = applyLuaToolsMetadata(opts)
			res.luaToolsStatus = status
			res.luaDLCIDs = append(res.luaDLCIDs, dlcIDs...)
		case config.MetadataPriorityRyuu:
			var dlcIDs []int
			status, ready, reason, dlcIDs = applyRyuuMetadata(opts)
			res.ryuuStatus = status
			res.luaDLCIDs = append(res.luaDLCIDs, dlcIDs...)
		}
		if ready {
			covered = true
			break
		}
		if reason != "" {
			skipped = append(skipped, fmt.Sprintf("%s: %s", providerLabel(provider), reason))
		}
		if idx == 0 && reason != "" {
			res.fallback = fmt.Sprintf("%s: %s", providerLabel(provider), reason)
		}
	}

	preseedDepotCache()
	res.manifestsSeeded = copyLocalManifests(opts.ManifestIDs)
	if hubcapPkg != nil {
		for depotID, manifestGID := range opts.ManifestIDs {
			if opts.PreservePins && opts.PinnedManifests[depotID] != "" {
				continue
			}
			if hasDepotManifest(depotID, manifestGID) {
				continue
			}
			data, ok := hubcapPkg.ManifestFiles[depotID]
			if !ok || len(data) == 0 {
				continue
			}
			res.manifestsSeeded += saveManifestToDepotCache(depotID, manifestGID, data)
		}
	}
	if !covered {
		res.warning = strings.Join(skipped, "; ")
	}
	return res
}

func providerLabel(provider string) string {
	switch provider {
	case config.MetadataPriorityLuaTools:
		return "lua.tools"
	case config.MetadataPriorityRyuu:
		return "Ryuu"
	default:
		return "Hubcap"
	}
}

func hubcapPreflightCoverage(opts *HandoffOptions) (bool, string, error) {
	if opts == nil || opts.NoProviderPreflight {
		return true, "", nil
	}
	selected := requiredSelectedDepots(opts)
	if len(selected) == 0 {
		return true, "", nil
	}
	for id := range selected {
		if opts.DepotKeys[id] != "" && opts.ManifestIDs[id] != "" {
			delete(selected, id)
		}
	}
	for _, depot := range metadata.ResolveDepotCatalog(opts.AppID) {
		if depot.Shared {
			delete(selected, depot.ID)
		}
	}
	if len(selected) == 0 {
		return true, "", nil
	}
	status, err := fetchHubcapAppStatus(opts.AppID)
	if err != nil {
		return true, "", err
	}
	if !status.ManifestFileExists {
		return false, fmt.Sprintf("Hubcap has no manifest for AppID %d", opts.AppID), nil
	}
	contents, err := fetchHubcapContents(opts.AppID)
	if err != nil {
		return true, "", err
	}
	covered := make(map[int]bool, len(contents.Manifests))
	for _, item := range contents.Manifests {
		id, err := strconv.Atoi(strings.TrimSpace(item.DepotID))
		if err == nil && id > 0 {
			covered[id] = true
		}
	}
	var missing []int
	for id := range selected {
		if !covered[id] {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		sort.Ints(missing)
		return false, fmt.Sprintf("Hubcap manifest does not cover selected depot(s) %v", missing), nil
	}
	return true, fmt.Sprintf("Hubcap manifest covers %d selected depot(s)", len(selected)), nil
}

func applyHubcapMetadata(opts *HandoffOptions) (string, bool, string, *metadata.HubcapPackage) {
	hubcapKey := config.GetHubcapKey()
	if hubcapKey == "" {
		return "skipped (no API key)", false, "skipped (no API key)", nil
	}
	if opts.HubcapMode == "lua" || opts.HubcapMode == "lua-base" {
		luaOpts := cloneHandoffOptions(opts)
		manifest, err := metadata.FetchHubcapLua(opts.AppID, opts.HubcapMode == "lua-base", opts.IgnoreMetadataBudget)
		if err != nil {
			status := fmt.Sprintf("unavailable: %v", err)
			return status, false, status, nil
		}
		_ = checkHubcapSnapshot(opts.AppID)
		warning := applyProviderManifest(luaOpts, manifest)
		mergeHandoffOptions(opts, luaOpts)
		if opts.SelectionAuthoritative {
			filterSelectedDepotMaps(opts)
		}
		ready := metadataCoversSelectedDepots(opts)
		status := fmt.Sprintf("applied %d depot key(s) and %d manifest ID(s)", len(luaOpts.DepotKeys), len(luaOpts.ManifestIDs))
		if warning != "" {
			status += "; " + warning
		}
		reason := ""
		if !ready {
			reason = "insufficient coverage for selected depots"
		}
		return status, ready, reason, nil
	}

	preflightNote := ""
	if ok, detail, err := hubcapPreflightCoverage(opts); err == nil {
		if !ok {
			return "preflight: " + detail, false, detail, nil
		}
		preflightNote = detail
	}

	pkg, err := fetchHubcapPackage(opts.AppID, hubcapKey, opts.IgnoreMetadataBudget)
	if err != nil {
		status := fmt.Sprintf("unavailable: %v", err)
		return status, false, status, nil
	}
	_ = checkHubcapSnapshot(opts.AppID)

	status := "checked (no metadata for this app)"
	reason := "no metadata for this app"
	if preflightNote != "" {
		status = preflightNote + "; " + status
	}
	ready := false
	if len(pkg.DepotKeys) > 0 || len(pkg.ManifestIDs) > 0 {
		mergeDepotMetadata(opts.DepotKeys, opts.ManifestIDs, pkg.DepotKeys, pkg.ManifestIDs)
		ready = metadataCoversSelectedDepots(opts)
		status = fmt.Sprintf("applied %d depot key(s) and %d manifest ID(s)", len(pkg.DepotKeys), len(pkg.ManifestIDs))
		if !ready {
			reason = "insufficient coverage for selected depots"
		}
	}
	if pkg.Warning != "" {
		status += "; " + pkg.Warning
		if !ready {
			reason += "; " + pkg.Warning
		}
	}
	return status, ready, reason, pkg
}

func applyLuaToolsMetadata(opts *HandoffOptions) (string, bool, string, []int) {
	if !metadata.LuaToolsSessionAvailable() {
		return "skipped (no session)", false, "skipped (no session)", nil
	}
	return applyLuaLikeMetadata(opts, resolveLuaToolsMetadata)
}

func applyRyuuMetadata(opts *HandoffOptions) (string, bool, string, []int) {
	if strings.TrimSpace(config.GetRyuuKey()) == "" {
		return "skipped (no auth key)", false, "skipped (no auth key)", nil
	}
	return applyLuaLikeMetadata(opts, resolveRyuuMetadata)
}

func applyLuaLikeMetadata(opts *HandoffOptions, resolve func(*HandoffOptions) string) (string, bool, string, []int) {
	luaOpts := cloneHandoffOptions(opts)
	warning := resolve(luaOpts)
	dlcIDs := append([]int(nil), luaOpts.DLCAppIDs...)
	mergeHandoffOptions(opts, luaOpts)
	if opts.SelectionAuthoritative {
		filterSelectedDepotMaps(opts)
	}

	ready := metadataCoversSelectedDepots(opts)
	status := fmt.Sprintf("applied %d depot key(s) and %d manifest ID(s)", len(luaOpts.DepotKeys), len(luaOpts.ManifestIDs))
	if warning != "" {
		status += "; " + warning
	}
	reason := ""
	if !ready {
		reason = "insufficient coverage for selected depots"
		if warning != "" {
			reason += "; " + warning
		}
	}
	return status, ready, reason, dlcIDs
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

func filterSelectedDepotMaps(opts *HandoffOptions) {
	if len(opts.SelectedDepots) == 0 {
		return
	}
	keep := func(depotID int) bool {
		return opts.SelectedDepots[depotID]
	}
	for id := range opts.DepotKeys {
		if !keep(id) {
			delete(opts.DepotKeys, id)
		}
	}
	for id := range opts.ManifestIDs {
		if !keep(id) {
			delete(opts.ManifestIDs, id)
		}
	}
	for id := range opts.PinnedManifests {
		if !keep(id) {
			delete(opts.PinnedManifests, id)
		}
	}
	for id := range opts.LocalManifestFiles {
		if !keep(id) {
			delete(opts.LocalManifestFiles, id)
		}
	}
}

func filterBlacklistedDepots(opts *HandoffOptions) {
	for _, depotID := range opts.BlacklistedDepots {
		if depotID <= 0 {
			continue
		}
		delete(opts.DepotKeys, depotID)
		delete(opts.ManifestIDs, depotID)
		delete(opts.PinnedManifests, depotID)
		delete(opts.LocalManifestFiles, depotID)
		if opts.SelectedDepots != nil {
			opts.SelectedDepots[depotID] = false
		}
	}
}

func resetSourceDepotBlacklist(opts *HandoffOptions, mgr *install.SLSConfigManager, catalog []metadata.AppDepot) {
	if strings.TrimSpace(opts.ImportSource) == "" {
		return
	}
	for _, depot := range catalog {
		if depot.ID > 0 {
			mgr.RemoveAppID("DepotBlacklist", depot.ID)
		}
	}
}

func applyBlacklistedDepots(opts *HandoffOptions, mgr *install.SLSConfigManager) {
	for _, depotID := range opts.BlacklistedDepots {
		if depotID <= 0 {
			continue
		}
		mgr.AddAppID("DepotBlacklist", depotID)
		mgr.RemoveAppID("AdditionalDepots", depotID)
		mgr.RemoveMapEntry("ManifestIds", strconv.Itoa(depotID))
		mgr.RemoveMapEntry("DecryptionKeys", strconv.Itoa(depotID))
	}
}

func pruneUnselectedContent(opts *HandoffOptions, mgr *install.SLSConfigManager, catalog []metadata.AppDepot) {
	if !opts.PreserveUnlistedDLCs {
		selectedDLCs := make(map[int]bool, len(opts.DLCAppIDs))
		for _, id := range opts.DLCAppIDs {
			selectedDLCs[id] = true
		}
		for dlcID := range mgr.GetDLCData(opts.AppID) {
			if selectedDLCs[dlcID] {
				continue
			}
			mgr.RemoveAppID("AdditionalApps", dlcID)
			mgr.RemoveAppID("AdditionalDepots", dlcID)
			mgr.RemoveMapEntry("ManifestIds", strconv.Itoa(dlcID))
			mgr.RemoveMapEntry("DecryptionKeys", strconv.Itoa(dlcID))
		}
	}

	if opts.SelectedDepots == nil {
		return
	}
	syncDepotBlacklist(opts, mgr, catalog)
	for _, depot := range catalog {
		if depot.Shared || opts.SelectedDepots[depot.ID] {
			continue
		}
		mgr.RemoveAppID("AdditionalDepots", depot.ID)
		mgr.RemoveMapEntry("ManifestIds", strconv.Itoa(depot.ID))
		mgr.RemoveMapEntry("DecryptionKeys", strconv.Itoa(depot.ID))
	}
}

// syncDepotBlacklist prevents Steam from requesting depots the user did not
// select. Without this, SLSsteam can still auto-add an appinfo depot and fail
// with "Missing decryption key" after the key was pruned.
func syncDepotBlacklist(opts *HandoffOptions, mgr *install.SLSConfigManager, catalog []metadata.AppDepot) {
	known := make(map[int]bool, len(catalog))
	for _, depot := range catalog {
		known[depot.ID] = true
		selected, ok := opts.SelectedDepots[depot.ID]
		if !ok {
			continue
		}
		if depot.Shared || selected {
			mgr.RemoveAppID("DepotBlacklist", depot.ID)
			continue
		}
		mgr.AddAppID("DepotBlacklist", depot.ID)
	}
	for depotID, selected := range opts.SelectedDepots {
		if known[depotID] {
			continue
		}
		if selected {
			mgr.RemoveAppID("DepotBlacklist", depotID)
			continue
		}
		mgr.AddAppID("DepotBlacklist", depotID)
	}
}

func installPrerequisiteIssues(opts HandoffOptions, mrcs map[string]string, manifestsSeeded int) []string {
	var issues []string
	usableDepots := 0
	for depotID, manifestID := range opts.ManifestIDs {
		manifestID = strings.TrimSpace(manifestID)
		if depotID <= 0 || manifestID == "" {
			continue
		}
		if validDepotKey(opts.DepotKeys[depotID]) || hasDepotManifest(depotID, manifestID) {
			usableDepots++
		}
	}
	if usableDepots == 0 {
		issues = append(issues, "no download-ready depot: a depot needs a manifest ID plus a decryption key or cached manifest file")
	}
	if len(mrcs) == 0 && manifestsSeeded == 0 {
		issues = append(issues, "no manifest request code was resolved and no manifest file was seeded")
	}
	return issues
}

func cloneHandoffOptions(opts *HandoffOptions) *HandoffOptions {
	clone := *opts
	clone.DLCAppIDs = append([]int(nil), opts.DLCAppIDs...)
	clone.DLCDetails = cloneIntStringMap(opts.DLCDetails)
	clone.DepotKeys = cloneIntStringMap(opts.DepotKeys)
	clone.ManifestIDs = cloneIntStringMap(opts.ManifestIDs)
	clone.AppTokens = cloneIntStringMap(opts.AppTokens)
	clone.PinnedManifests = cloneIntStringMap(opts.PinnedManifests)
	clone.SelectedDepots = make(map[int]bool, len(opts.SelectedDepots))
	for id, selected := range opts.SelectedDepots {
		clone.SelectedDepots[id] = selected
	}
	clone.LocalManifestFiles = make(map[int][]byte, len(opts.LocalManifestFiles))
	for depotID, data := range opts.LocalManifestFiles {
		clone.LocalManifestFiles[depotID] = append([]byte(nil), data...)
	}
	return &clone
}

func mergeHandoffOptions(dst, src *HandoffOptions) {
	mergeDepotMetadata(dst.DepotKeys, dst.ManifestIDs, src.DepotKeys, src.ManifestIDs)
	for appID, token := range src.AppTokens {
		if dst.AppTokens[appID] == "" {
			dst.AppTokens[appID] = token
		}
	}
	if len(src.DLCDetails) > 0 {
		if dst.DLCDetails == nil {
			dst.DLCDetails = make(map[int]string, len(src.DLCDetails))
		}
		for appID, name := range src.DLCDetails {
			if metadata.IsPlaceholderDLCName(appID, dst.DLCDetails[appID]) {
				dst.DLCDetails[appID] = name
			}
		}
	}
	known := make(map[int]bool, len(dst.DLCAppIDs))
	for _, appID := range dst.DLCAppIDs {
		known[appID] = true
	}
	for _, appID := range src.DLCAppIDs {
		if !known[appID] {
			known[appID] = true
			dst.DLCAppIDs = append(dst.DLCAppIDs, appID)
		}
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
