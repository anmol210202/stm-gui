package appservice

import (
	"fmt"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"stm/internal/appstate"
	"stm/internal/assurance"
	"stm/internal/cheevo"
	"stm/internal/config"
	"stm/internal/depotplan"
	"stm/internal/handoff"
	"stm/internal/install"
	"stm/internal/luafile"
	"stm/internal/metadata"
	"stm/internal/planner"
	"stm/internal/postinstall"
	"stm/internal/preflight"
	"stm/internal/progress"
	"stm/internal/steam"
)

// LibraryGameSummary represents a managed app in the library list.
type LibraryGameSummary struct {
	AppID        int                        `json:"app_id"`
	Name         string                     `json:"name"`
	Installed    bool                       `json:"installed"`
	Download     appstate.DownloadState     `json:"download"`
	Saves        appstate.SaveState         `json:"saves"`
	Achievements appstate.AchievementState  `json:"achievements"`
	LastVerified string                     `json:"last_verified,omitempty"`
}

// DLCEntry describes one DLC child app for an app.
type DLCEntry struct {
	AppID    int    `json:"app_id"`
	Name     string `json:"name"`
	Selected bool   `json:"selected"`
}

// GameDetails aggregates metadata, DLCs, depot readiness, and preflight state for one app.
type GameDetails struct {
	AppID              int                 `json:"app_id"`
	Name               string              `json:"name"`
	Type               string              `json:"type"`
	ShortDescription   string              `json:"short_description,omitempty"`
	HeaderImage        string              `json:"header_image,omitempty"`
	ReleaseDate        string              `json:"release_date,omitempty"`
	Developers         []string            `json:"developers,omitempty"`
	Publishers         []string            `json:"publishers,omitempty"`
	OwnedOrFamily      bool                `json:"owned_or_family"`
	DLCs               []DLCEntry          `json:"dlcs"`
	DepotPlan          depotplan.Plan      `json:"depot_plan"`
	Plan               planner.Plan        `json:"plan"`
	Preflight          PreflightReportDTO  `json:"preflight"`
	SchemaFetchEnabled bool                `json:"schema_fetch_enabled"`
}

// LuaImportPreview summarizes a static .lua or .zip import before staging.
type LuaImportPreview struct {
	Source            string         `json:"source"`
	AppID             int            `json:"app_id"`
	AppName           string         `json:"app_name"`
	SHA256            string         `json:"sha256"`
	SHA256Short       string         `json:"sha256_short"`
	BuildID           string         `json:"build_id,omitempty"`
	AutoLock          bool           `json:"auto_lock"`
	EffectiveLock     bool           `json:"effective_lock"`
	ActivePinCount    int            `json:"active_pin_count"`
	DepotKeyCount     int            `json:"depot_key_count"`
	AppTokenCount     int            `json:"app_token_count"`
	DLCAppIDs         []int          `json:"dlc_app_ids,omitempty"`
	DLCNames          map[int]string `json:"dlc_names,omitempty"`
	BlacklistedDepots []int          `json:"blacklisted_depots,omitempty"`
	MatchedManifests  int            `json:"matched_manifests"`
}

// AddGameRequest configures adding or importing a game.
type AddGameRequest struct {
	AppID                  int            `json:"app_id,omitempty"`
	ImportSource           string         `json:"import_source,omitempty"`
	OverrideName           string         `json:"override_name,omitempty"`
	LockOverride           int            `json:"lock_override"` // -1 auto, 0 off, 1 on
	AutoInstall            bool           `json:"auto_install"`
	PostInstall            bool           `json:"post_install"`
	LibraryOnly            bool           `json:"library_only"`
	Strict                 bool           `json:"strict"`
	AllowIncomplete        bool           `json:"allow_incomplete"`
	MetadataPriority       string         `json:"metadata_priority,omitempty"`
	NoProviderPreflight    bool           `json:"no_provider_preflight"`
	HubcapMode             string         `json:"hubcap_mode,omitempty"`
	RyuuBranch             string         `json:"ryuu_branch,omitempty"`
	IgnoreMetadataBudget   bool           `json:"ignore_metadata_budget"`
	SelectedDLCs           []int          `json:"selected_dlcs,omitempty"`
	SelectedDepots         map[int]bool   `json:"selected_depots,omitempty"`
	SelectionAuthoritative bool           `json:"selection_authoritative"`
	InstallWaitTimeout     time.Duration  `json:"-"`
}

// AddGameResult reports the full staged/install outcome for AddGame.
type AddGameResult struct {
	AppID           int                        `json:"app_id"`
	AppName         string                     `json:"app_name"`
	ImportNote      string                     `json:"import_note,omitempty"`
	Preflight       PreflightReportDTO         `json:"preflight"`
	Handoff         *handoff.HandoffResult     `json:"handoff,omitempty"`
	InstallStatus   *handoff.NativeInstallStatus `json:"install_status,omitempty"`
	InstallComplete bool                       `json:"install_complete"`
	InstallStarted  bool                       `json:"install_started"`
	InstallError    string                     `json:"install_error,omitempty"`
	Saves           assurance.SaveStatus         `json:"saves"`
	Achievements    assurance.AchievementStatus  `json:"achievements"`
	PostTasks       []string                   `json:"post_tasks,omitempty"`
	PostError       string                     `json:"post_error,omitempty"`
}

// VerifyResult captures per-app verification gate results.
type VerifyResult struct {
	AppID        int                          `json:"app_id"`
	AppName      string                       `json:"app_name"`
	Installed    bool                         `json:"installed"`
	Download     appstate.DownloadState       `json:"download"`
	Saves        assurance.SaveStatus         `json:"saves"`
	Achievements assurance.AchievementStatus  `json:"achievements"`
	Passed       bool                         `json:"passed"`
}

// RepairResult captures per-app repair outcome.
type RepairResult struct {
	AppID        int                          `json:"app_id"`
	AppName      string                       `json:"app_name"`
	Handoff      *handoff.HandoffResult       `json:"handoff,omitempty"`
	Installed    bool                         `json:"installed"`
	Download     appstate.DownloadState       `json:"download"`
	Saves        assurance.SaveStatus         `json:"saves"`
	Achievements assurance.AchievementStatus  `json:"achievements"`
	Passed       bool                         `json:"passed"`
}

// SearchStore queries the Steam Store by title or numeric AppID.
func (s *Service) SearchStore(query string) ([]metadata.SearchItem, error) {
	trimmed := strings.TrimSpace(query)
	if trimmed == "" {
		return nil, fmt.Errorf("search query is required")
	}
	if id, err := strconv.Atoi(trimmed); err == nil && id > 0 {
		item, err := metadata.ResolveStoreApp(id)
		if err != nil {
			return nil, err
		}
		if item == nil {
			return nil, nil
		}
		return []metadata.SearchItem{*item}, nil
	}
	return metadata.SearchStore(trimmed)
}

// SearchHubcap searches the Hubcap library without consuming download quota.
func (s *Service) SearchHubcap(query string, limit int) ([]metadata.HubcapLibraryGame, error) {
	if config.GetHubcapKey() == "" {
		return nil, fmt.Errorf("Hubcap API key is not configured")
	}
	if limit <= 0 {
		limit = 50
	}
	return metadata.SearchHubcapLibrary(strings.TrimSpace(query), limit)
}

// ExpandPackage fetches included apps for a Steam package/sub ID.
func (s *Service) ExpandPackage(packageID int) (*metadata.PackageInfo, error) {
	return metadata.FetchPackageDetails(packageID)
}

// ListLibrary returns managed apps merged from SLSsteam config and appstate.
func (s *Service) ListLibrary() ([]LibraryGameSummary, error) {
	idSet := make(map[int]bool)
	if unlocked, err := handoff.ListUnlockedApps(); err == nil {
		for _, id := range unlocked {
			if id > 0 {
				idSet[id] = true
			}
		}
	}
	if tracked, err := appstate.UnlockedApps(); err == nil {
		for _, id := range tracked {
			if id > 0 {
				idSet[id] = true
			}
		}
	}

	store, err := appstate.Load()
	if err != nil {
		store = appstate.NewStore()
	}

	ids := make([]int, 0, len(idSet))
	for id := range idSet {
		ids = append(ids, id)
	}
	sort.Ints(ids)

	result := make([]LibraryGameSummary, 0, len(ids))
	for _, id := range ids {
		rec, ok := store.Get(id)
		if !ok {
			rec = appstate.Record{AppID: id}
		}
		if strings.TrimSpace(rec.Name) == "" {
			if resolved := metadata.ResolveAppName(id); resolved != "" {
				rec.Name = resolved
			} else {
				rec.Name = fmt.Sprintf("App %d", id)
			}
		}
		result = append(result, LibraryGameSummary{
			AppID:        id,
			Name:         rec.Name,
			Installed:    rec.Installed,
			Download:     rec.Download,
			Saves:        rec.Saves,
			Achievements: rec.Achievements,
			LastVerified: rec.LastVerified,
		})
	}
	return result, nil
}

func configuredDLCsForApp(appID int) map[int]string {
	cfgPath, err := handoff.ResolveConfigFile()
	if err != nil {
		return nil
	}
	content, err := os.ReadFile(cfgPath)
	if err != nil {
		return nil
	}
	return install.ParseSLSConfig(string(content)).GetDLCData(appID)
}

func fallbackDLCList(appID int, preferred map[int]string) ([]int, map[int]string) {
	seen := make(map[int]bool)
	ids := []int{}
	add := func(id int) {
		if id <= 0 || id == appID || seen[id] {
			return
		}
		seen[id] = true
		ids = append(ids, id)
	}
	if record, ok, err := appstate.Get(appID); err == nil && ok {
		for _, id := range record.Achievements.CheckedAppIDs {
			add(id)
		}
	}
	configured := configuredDLCsForApp(appID)
	for id := range configured {
		add(id)
	}
	sort.Ints(ids)

	names := make(map[int]string, len(ids))
	for id, name := range preferred {
		if seen[id] && strings.TrimSpace(name) != "" {
			names[id] = strings.TrimSpace(name)
		}
	}
	for id, name := range configured {
		if seen[id] && metadata.IsPlaceholderDLCName(id, names[id]) && strings.TrimSpace(name) != "" {
			names[id] = strings.TrimSpace(name)
		}
	}
	for id, name := range metadata.ResolveDLCNamesFromAppInfo(ids) {
		if seen[id] && metadata.IsPlaceholderDLCName(id, names[id]) {
			names[id] = strings.TrimSpace(name)
		}
	}
	for _, id := range ids {
		if strings.TrimSpace(names[id]) == "" {
			names[id] = fmt.Sprintf("App %d", id)
		}
	}
	return ids, names
}

func resolveAppMetadata(appID int) (string, *metadata.GameInfo, []int, map[int]string) {
	var info *metadata.GameInfo
	if fetched, err := metadata.FetchAppDetails(appID); err == nil && fetched != nil {
		info = fetched
	}

	name := ""
	dlcIDs := []int{}
	dlcNames := make(map[int]string)
	seen := make(map[int]bool)
	if info != nil {
		name = strings.TrimSpace(info.Name)
		for _, id := range info.DLCAppIDs {
			if id <= 0 || id == appID || seen[id] {
				continue
			}
			seen[id] = true
			dlcIDs = append(dlcIDs, id)
		}
		for id, dlcName := range info.DLCNames {
			if seen[id] && strings.TrimSpace(dlcName) != "" {
				dlcNames[id] = strings.TrimSpace(dlcName)
			}
		}
	}

	if len(dlcIDs) == 0 {
		dlcIDs, dlcNames = fallbackDLCList(appID, dlcNames)
	} else {
		configured := configuredDLCsForApp(appID)
		for id, dlcName := range metadata.ResolveDLCNamesFromAppInfo(dlcIDs) {
			if metadata.IsPlaceholderDLCName(id, dlcNames[id]) {
				dlcNames[id] = strings.TrimSpace(dlcName)
			}
		}
		for id, dlcName := range configured {
			if metadata.IsPlaceholderDLCName(id, dlcNames[id]) && strings.TrimSpace(dlcName) != "" {
				dlcNames[id] = strings.TrimSpace(dlcName)
			}
		}
		for _, id := range dlcIDs {
			if strings.TrimSpace(dlcNames[id]) == "" {
				dlcNames[id] = fmt.Sprintf("App %d", id)
			}
		}
	}

	if name == "" {
		name = metadata.ResolveAppNameFromAppInfo(appID)
	}
	if name == "" {
		if record, ok, err := appstate.Get(appID); err == nil && ok {
			name = record.Name
		}
	}
	if name == "" {
		name = fmt.Sprintf("App %d", appID)
	}
	return name, info, dlcIDs, dlcNames
}

// GetGameDetails returns full metadata, DLCs, depot plan, and preflight checks for appID.
func (s *Service) GetGameDetails(appID int, language string) (GameDetails, error) {
	if appID <= 0 {
		return GameDetails{}, fmt.Errorf("invalid AppID %d", appID)
	}
	if strings.TrimSpace(language) == "" {
		language = "english"
	}

	name, info, dlcIDs, dlcNames := resolveAppMetadata(appID)
	appType := "app"
	var shortDesc, headerImg, releaseDate string
	var developers, publishers []string
	if info != nil {
		if info.Type != "" {
			appType = info.Type
		}
		shortDesc = info.ShortDescription
		headerImg = info.HeaderImage
		releaseDate = info.ReleaseDate
		developers = info.Developers
		publishers = info.Publishers
	}

	configured := configuredDLCsForApp(appID)
	dlcEntries := make([]DLCEntry, 0, len(dlcIDs))
	for _, id := range dlcIDs {
		_, isConfigured := configured[id]
		selected := len(configured) == 0 || isConfigured
		dlcEntries = append(dlcEntries, DLCEntry{
			AppID:    id,
			Name:     dlcNames[id],
			Selected: selected,
		})
	}

	dPlan := depotplan.Load(appID, nil, runtime.GOOS)
	pInput := planner.Collect(appID, name, appType, dlcIDs, language)
	builtPlan := planner.Build(pInput)

	planKeys := make(map[int]string)
	planManifests := make(map[int]string)
	for _, d := range builtPlan.Depots {
		id, convErr := strconv.Atoi(d.DepotID)
		if convErr != nil || id <= 0 {
			continue
		}
		if d.KeyReady {
			planKeys[id] = "available"
		}
		if d.ManifestReady {
			planManifests[id] = "available"
		}
	}
	pf := toPreflightReportDTO(preflight.Evaluate(preflight.Options{
		AppID:       appID,
		DepotKeys:   planKeys,
		ManifestIDs: planManifests,
	}))

	owned := config.FamilyOwnedAppIDs()
	return GameDetails{
		AppID:              appID,
		Name:               name,
		Type:               appType,
		ShortDescription:   shortDesc,
		HeaderImage:        headerImg,
		ReleaseDate:        releaseDate,
		Developers:         developers,
		Publishers:         publishers,
		OwnedOrFamily:      owned[appID] != "",
		DLCs:               dlcEntries,
		DepotPlan:          dPlan,
		Plan:               builtPlan,
		Preflight:          pf,
		SchemaFetchEnabled: assurance.SLSsteamSchemaFetchEnabled(),
	}, nil
}

// RefreshSteamCMDCatalog fetches depot metadata for an app via SteamCMD fallback.
func (s *Service) RefreshSteamCMDCatalog(appID int) ([]metadata.AppDepot, error) {
	if appID <= 0 {
		return nil, fmt.Errorf("invalid AppID %d", appID)
	}
	depots := metadata.ResolveAppDepots(appID)
	if len(depots) == 0 {
		depots = metadata.ResolveLuaDepots(appID)
	}
	if len(depots) == 0 {
		return metadata.ResolveDepotCatalog(appID), nil
	}
	return depots, nil
}

// PreviewLuaImport statically parses a .lua file, directory, or .zip bundle without executing Lua.
func (s *Service) PreviewLuaImport(source string, overrideAppID int, lockOverride int) (LuaImportPreview, error) {
	parsed, manifests, err := luafile.Load(source)
	if err != nil {
		return LuaImportPreview{}, err
	}
	appID := parsed.AppID
	if overrideAppID > 0 {
		if appID > 0 && appID != overrideAppID {
			return LuaImportPreview{}, fmt.Errorf("lua file is for AppID %d, not %d", appID, overrideAppID)
		}
		appID = overrideAppID
	}
	if appID <= 0 {
		return LuaImportPreview{}, fmt.Errorf("could not determine AppID from %s", source)
	}
	parsed.AppID = appID
	_ = metadata.SaveLuaDepotCatalog(parsed)

	autoLock := parsed.BuildID != ""
	lock := autoLock
	if lockOverride == 1 {
		lock = true
	} else if lockOverride == 0 {
		lock = false
	}

	translated := metadata.TranslateLuaFile(parsed, lock)
	if translated == nil {
		return LuaImportPreview{}, fmt.Errorf("failed translating %s", source)
	}
	appName, _, _, _ := resolveAppMetadata(appID)
	shortHash := parsed.SHA256
	if len(shortHash) > 12 {
		shortHash = shortHash[:12]
	}

	return LuaImportPreview{
		Source:            source,
		AppID:             appID,
		AppName:           appName,
		SHA256:            parsed.SHA256,
		SHA256Short:       shortHash,
		BuildID:           parsed.BuildID,
		AutoLock:          autoLock,
		EffectiveLock:     lock,
		ActivePinCount:    len(parsed.ActivePins()),
		DepotKeyCount:     len(translated.DepotKeys),
		AppTokenCount:     len(translated.AppTokens),
		DLCAppIDs:         translated.ExtraAppIDs,
		DLCNames:          translated.ExtraAppNames,
		BlacklistedDepots: parsed.BlacklistedDepots,
		MatchedManifests:  len(manifests),
	}, nil
}

// AddGame registers an AppID or imports a Lua/ZIP bundle, performs preflight checks,
// stages SLSsteam configuration/plugins, and optionally triggers native installation.
func (s *Service) AddGame(req AddGameRequest, sink progress.Sink) (AddGameResult, error) {
	if req.LibraryOnly {
		req.AutoInstall = false
		req.PostInstall = false
	}

	var opts handoff.HandoffOptions
	var appID int
	var appName string
	var dlcs []int
	var dlcNames map[int]string
	var importNote string

	if strings.TrimSpace(req.ImportSource) != "" {
		parsed, manifests, err := luafile.Load(req.ImportSource)
		if err != nil {
			return AddGameResult{}, err
		}
		appID = parsed.AppID
		if req.AppID > 0 {
			if appID > 0 && appID != req.AppID {
				return AddGameResult{}, fmt.Errorf("lua file is for AppID %d, not %d", appID, req.AppID)
			}
			appID = req.AppID
		}
		if appID <= 0 {
			return AddGameResult{}, fmt.Errorf("could not determine AppID from %s", req.ImportSource)
		}
		parsed.AppID = appID
		_ = metadata.SaveLuaDepotCatalog(parsed)

		lock := parsed.BuildID != ""
		if req.LockOverride == 1 {
			lock = true
		} else if req.LockOverride == 0 {
			lock = false
		}
		translated := metadata.TranslateLuaFile(parsed, lock)
		if translated == nil {
			return AddGameResult{}, fmt.Errorf("failed translating %s", req.ImportSource)
		}

		appName = strings.TrimSpace(req.OverrideName)
		dlcNames = make(map[int]string)
		seenDLC := make(map[int]bool)
		addDLC := func(id int) {
			if id <= 0 || id == appID || seenDLC[id] {
				return
			}
			seenDLC[id] = true
			dlcs = append(dlcs, id)
		}
		for _, id := range translated.ExtraAppIDs {
			addDLC(id)
			if name := strings.TrimSpace(translated.ExtraAppNames[id]); seenDLC[id] && name != "" {
				dlcNames[id] = name
			}
		}
		resolvedName, _, storeDLCs, storeDLCNames := resolveAppMetadata(appID)
		if appName == "" {
			appName = resolvedName
		}
		for _, id := range storeDLCs {
			addDLC(id)
		}
		for id, name := range storeDLCNames {
			if seenDLC[id] && metadata.IsPlaceholderDLCName(id, dlcNames[id]) && strings.TrimSpace(name) != "" {
				dlcNames[id] = strings.TrimSpace(name)
			}
		}
		sort.Ints(dlcs)

		shortHash := parsed.SHA256
		if len(shortHash) > 12 {
			shortHash = shortHash[:12]
		}
		buildID := parsed.BuildID
		if buildID == "" {
			buildID = "none"
		}
		lockState := "off"
		if lock {
			lockState = "on"
		}
		importNote = fmt.Sprintf("%s (sha256 %s, build %s, %d active pin(s), lock %s)",
			req.ImportSource, shortHash, buildID, len(parsed.ActivePins()), lockState)

		opts = handoff.HandoffOptions{
			AppID:              appID,
			AppName:            appName,
			DLCAppIDs:          dlcs,
			DLCDetails:         dlcNames,
			DepotKeys:          translated.DepotKeys,
			AppTokens:          translated.AppTokens,
			AutoInstall:        req.AutoInstall,
			ImportSource:       req.ImportSource,
			PinnedManifests:    translated.ManifestIDs,
			PreservePins:       lock,
			LocalManifestFiles: manifests,
			BlacklistedDepots:  parsed.BlacklistedDepots,
		}
	} else {
		if req.AppID <= 0 {
			return AddGameResult{}, fmt.Errorf("AppID or import source is required")
		}
		appID = req.AppID
		progress.Info(sink, fmt.Sprintf("Resolving details for AppID %d...", appID))
		resolvedName, _, storeDLCs, storeDLCNames := resolveAppMetadata(appID)
		appName = strings.TrimSpace(req.OverrideName)
		if appName == "" {
			appName = resolvedName
		}
		dlcs = storeDLCs
		dlcNames = storeDLCNames
		opts = handoff.HandoffOptions{
			AppID:      appID,
			AppName:    appName,
			DLCAppIDs:  dlcs,
			DLCDetails: dlcNames,
			AutoInstall: req.AutoInstall,
		}
	}

	if len(req.SelectedDLCs) > 0 {
		selectedSet := make(map[int]bool, len(req.SelectedDLCs))
		filtered := make([]int, 0, len(req.SelectedDLCs))
		for _, id := range req.SelectedDLCs {
			if id > 0 && id != appID && !selectedSet[id] {
				selectedSet[id] = true
				filtered = append(filtered, id)
			}
		}
		sort.Ints(filtered)
		opts.DLCAppIDs = filtered
	}

	opts.SelectedDepots = req.SelectedDepots
	opts.SelectionAuthoritative = req.SelectionAuthoritative
	opts.MetadataPriority = config.NormalizeMetadataPriority(req.MetadataPriority)
	opts.NoProviderPreflight = req.NoProviderPreflight
	opts.HubcapMode = req.HubcapMode
	opts.RyuuBranch = strings.TrimSpace(req.RyuuBranch)
	opts.IgnoreMetadataBudget = req.IgnoreMetadataBudget || handoff.IgnoreMetadataBudgetFromEnv()
	if owned := config.FamilyOwnedAppIDs(); len(owned) > 0 {
		opts.OwnedAppIDs = make(map[int]bool, len(owned))
		for id := range owned {
			opts.OwnedAppIDs[id] = true
		}
	}

	readiness := preflight.Evaluate(preflight.Options{
		AppID:            appID,
		AutoInstall:      req.AutoInstall,
		LibraryOnly:      req.LibraryOnly,
		MetadataPriority: opts.MetadataPriority,
		DepotKeys:        opts.DepotKeys,
		ManifestIDs:      opts.ManifestIDs,
		SelectedDepots:   opts.SelectedDepots,
	})
	pfDTO := toPreflightReportDTO(readiness)
	result := AddGameResult{
		AppID:      appID,
		AppName:    appName,
		ImportNote: importNote,
		Preflight:  pfDTO,
	}

	if req.Strict && (pfDTO.HasBlocking || pfDTO.HasWarnings) {
		return result, fmt.Errorf("strict setup preflight check failed; no changes were staged")
	}
	if req.AutoInstall && pfDTO.HasBlocking && !req.AllowIncomplete {
		return result, fmt.Errorf("setup preflight has blocking issues; native install was not started")
	}

	progress.Info(sink, fmt.Sprintf("Staging %s (%d) into SLSsteam...", appName, appID))
	res, err := handoff.PerformHandoff(opts)
	if err != nil {
		return result, fmt.Errorf("handoff failed for AppID %d: %w", appID, err)
	}
	if res == nil {
		return result, fmt.Errorf("handoff returned no result for AppID %d", appID)
	}
	result.Handoff = res

	if res.AutoInstall && len(res.AssuranceIssues) == 0 && res.PipeSent {
		timeout := req.InstallWaitTimeout
		if timeout <= 0 {
			timeout = 30 * time.Second
		}
		progress.Info(sink, "Waiting for Steam to start native install...")
		status, waitErr := handoff.WaitForNativeInstall(appID, timeout)
		result.InstallStatus = status
		if waitErr != nil {
			result.InstallError = waitErr.Error()
		} else if status != nil {
			result.InstallComplete = status.Complete
			result.InstallStarted = status.Started
		}
	}

	stateStatus, stateErr := handoff.InstallStatus(appID)
	var dlState appstate.DownloadState
	var installed bool
	if stateStatus != nil {
		dlState, installed = downloadStateFromInstallStatus("", stateStatus.Detail, stateStatus.BytesToDownload, stateStatus.SizeOnDisk, stateStatus.Complete, stateStatus.Started, stateErr)
	} else {
		dlState, installed = downloadStateFromInstallStatus("", "", 0, 0, false, false, stateErr)
	}
	result.Saves = assurance.CheckSaves()
	result.Achievements = assurance.CheckAchievementsWithSkips(appID, res.DLCAppIDs, res.AchievementSkips)
	_ = appstate.Upsert(buildAppRecord(appID, appName, dlState, installed, result.Saves, result.Achievements))

	if req.PostInstall && req.AutoInstall && result.InstallComplete {
		progress.Info(sink, "Running post-install tasks...")
		postRes, postErr := postinstall.Run(postinstall.Options{
			AppID:            appID,
			RefreshShortcuts: true,
		})
		if postRes != nil {
			result.PostTasks = postRes.Tasks
		}
		if postErr != nil {
			result.PostError = postErr.Error()
		}
	}

	return result, nil
}

// VerifyGame evaluates install, save, and achievement release gates and persists the state.
func (s *Service) VerifyGame(appID int) (VerifyResult, error) {
	if appID <= 0 {
		return VerifyResult{}, fmt.Errorf("invalid AppID %d", appID)
	}
	name, _, dlcIDs, _ := resolveAppMetadata(appID)
	installStatus, installErr := handoff.InstallStatus(appID)
	var dlState appstate.DownloadState
	var installed bool
	if installStatus != nil {
		dlState, installed = downloadStateFromInstallStatus("", installStatus.Detail, installStatus.BytesToDownload, installStatus.SizeOnDisk, installStatus.Complete, installStatus.Started, installErr)
	} else {
		dlState, installed = downloadStateFromInstallStatus("", "", 0, 0, false, false, installErr)
	}
	saves := assurance.CheckSaves()
	achievements := assurance.CheckAchievements(appID, dlcIDs)
	_ = appstate.Upsert(buildAppRecord(appID, name, dlState, installed, saves, achievements))

	return VerifyResult{
		AppID:        appID,
		AppName:      name,
		Installed:    installed,
		Download:     dlState,
		Saves:        saves,
		Achievements: achievements,
		Passed:       installed && saves.Ready && achievements.Ready,
	}, nil
}

// RepairGame repairs CloudRedirect config and re-runs handoff for appID without auto-installing.
func (s *Service) RepairGame(appID int, ignoreBudget bool, metadataPriority string) (RepairResult, error) {
	if appID <= 0 {
		return RepairResult{}, fmt.Errorf("invalid AppID %d", appID)
	}
	name, _, dlcIDs, dlcNames := resolveAppMetadata(appID)
	_ = install.EnsureCloudRedirectConfig()

	res, err := handoff.PerformHandoff(handoff.HandoffOptions{
		AppID:                appID,
		AppName:              name,
		DLCAppIDs:            dlcIDs,
		DLCDetails:           dlcNames,
		IgnoreMetadataBudget: ignoreBudget || handoff.IgnoreMetadataBudgetFromEnv(),
		MetadataPriority:     config.NormalizeMetadataPriority(metadataPriority),
	})
	if err != nil {
		return RepairResult{}, err
	}

	installStatus, installErr := handoff.InstallStatus(appID)
	var dlState appstate.DownloadState
	var installed bool
	if installStatus != nil {
		dlState, installed = downloadStateFromInstallStatus("", installStatus.Detail, installStatus.BytesToDownload, installStatus.SizeOnDisk, installStatus.Complete, installStatus.Started, installErr)
	} else {
		dlState, installed = downloadStateFromInstallStatus("", "", 0, 0, false, false, installErr)
	}
	saves := assurance.CheckSaves()
	achievements := assurance.CheckAchievementsWithSkips(appID, res.DLCAppIDs, res.AchievementSkips)
	_ = appstate.Upsert(buildAppRecord(appID, name, dlState, installed, saves, achievements))

	passed := len(res.AssuranceIssues) == 0 && saves.Ready && achievements.Ready
	return RepairResult{
		AppID:        appID,
		AppName:      name,
		Handoff:      res,
		Installed:    installed,
		Download:     dlState,
		Saves:        saves,
		Achievements: achievements,
		Passed:       passed,
	}, nil
}

// PostInstallGame runs post-install shortcut updates for appID.
func (s *Service) PostInstallGame(appID int) (*postinstall.Result, error) {
	if appID <= 0 {
		return nil, fmt.Errorf("invalid AppID %d", appID)
	}
	return postinstall.Run(postinstall.Options{
		AppID:            appID,
		RefreshShortcuts: true,
	})
}

// RemoveGame removes appID from SLSsteam config, appstate, and unlocked tracking.
func (s *Service) RemoveGame(appID int) error {
	if appID <= 0 {
		return fmt.Errorf("invalid AppID %d", appID)
	}
	if err := handoff.RemoveApp(appID); err != nil {
		return err
	}
	if store, err := appstate.Load(); err == nil {
		store.Delete(appID)
		_ = store.Save()
	}
	return appstate.ForgetUnlocked(appID)
}

// GenerateAchievements generates offline achievement schemas for one app or all installed apps.
func (s *Service) GenerateAchievements(appID int, all bool, lang string, force bool) ([]cheevo.GenerationResult, error) {
	if all && appID > 0 {
		return nil, fmt.Errorf("specify either an AppID or all, not both")
	}
	apiKey := config.GetSteamAPIKey()
	if apiKey == "" {
		return nil, fmt.Errorf("Steam Web API key is not configured")
	}
	sdir, err := steam.FindSteamDir()
	if err != nil || sdir == "" {
		return nil, fmt.Errorf("could not locate Steam installation directory")
	}
	if strings.TrimSpace(lang) == "" {
		lang = "english"
	}
	if appID > 0 {
		res, err := cheevo.GenerateForApp(nil, sdir, apiKey, appID, lang, force)
		if err != nil {
			return nil, fmt.Errorf("%s", config.RedactSecrets(err.Error()))
		}
		if res == nil {
			return nil, nil
		}
		return []cheevo.GenerationResult{*res}, nil
	}
	results, err := cheevo.GenerateForAllInstalled(nil, sdir, apiKey, lang, force)
	if err != nil {
		return nil, fmt.Errorf("%s", config.RedactSecrets(err.Error()))
	}
	return results, nil
}
