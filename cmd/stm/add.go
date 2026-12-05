package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"stm/internal/appstate"
	"stm/internal/assurance"
	"stm/internal/config"
	"stm/internal/handoff"
	"stm/internal/luafile"
	"stm/internal/metadata"
	"stm/internal/postinstall"
	"stm/internal/preflight"
	"stm/internal/ui"
)

func isLuaImportPath(value string) bool {
	ext := strings.ToLower(filepath.Ext(value))
	return ext == ".lua" || ext == ".zip"
}

func prepareLuaImport(source string, autoInstall bool, overrideAppID int, overrideName string, lockOverride int) (preparedAdd, error) {
	parsed, manifests, err := luafile.Load(source)
	if err != nil {
		return preparedAdd{}, err
	}

	appID := parsed.AppID
	if overrideAppID > 0 {
		if appID > 0 && appID != overrideAppID {
			return preparedAdd{}, fmt.Errorf("lua file is for AppID %d, not %d", appID, overrideAppID)
		}
		appID = overrideAppID
	}
	parsed.AppID = appID
	_ = metadata.SaveLuaDepotCatalog(parsed)
	if appID <= 0 {
		return preparedAdd{}, fmt.Errorf("could not determine AppID from %s; use --appid", source)
	}

	lock := lockOverride >= 0 && lockOverride == 1
	if lockOverride < 0 {
		lock = parsed.BuildID != ""
	}
	translated := metadata.TranslateLuaFile(parsed, lock)
	if translated == nil {
		return preparedAdd{}, fmt.Errorf("failed translating %s", source)
	}

	appName := strings.TrimSpace(overrideName)
	dlcIDs := []int{}
	dlcNames := make(map[int]string)
	seenDLC := make(map[int]bool)
	addDLC := func(id int) {
		if id <= 0 || id == appID || seenDLC[id] {
			return
		}
		seenDLC[id] = true
		dlcIDs = append(dlcIDs, id)
	}
	for _, id := range translated.ExtraAppIDs {
		addDLC(id)
		if name := strings.TrimSpace(translated.ExtraAppNames[id]); seenDLC[id] && name != "" {
			dlcNames[id] = name
		}
	}
	if info, err := fetchAppDetails(appID); err == nil && info != nil {
		if appName == "" {
			appName = strings.TrimSpace(info.Name)
		}
		for _, id := range info.DLCAppIDs {
			addDLC(id)
		}
		for id, name := range info.DLCNames {
			if !seenDLC[id] || strings.TrimSpace(name) == "" {
				continue
			}
			if metadata.IsPlaceholderDLCName(id, dlcNames[id]) {
				dlcNames[id] = strings.TrimSpace(name)
			}
		}
	} else if appName == "" {
		if localName := metadata.ResolveAppName(appID); localName != "" {
			appName = localName
		}
	}
	if appName == "" {
		appName = fmt.Sprintf("App %d", appID)
	}
	sort.Ints(dlcIDs)

	buildID := parsed.BuildID
	if buildID == "" {
		buildID = "none"
	}
	lockState := "off"
	if lock {
		lockState = "on"
	}
	note := fmt.Sprintf("%s (sha256 %s, build %s, %d active pin(s), lock %s)",
		source, parsed.SHA256[:12], buildID, len(parsed.ActivePins()), lockState)

	return preparedAdd{
		appID:    appID,
		appName:  appName,
		dlcs:     dlcIDs,
		dlcNames: dlcNames,
		note:     note,
		opts: handoff.HandoffOptions{
			AppID:                appID,
			AppName:              appName,
			DLCAppIDs:            dlcIDs,
			DLCDetails:           dlcNames,
			DepotKeys:            translated.DepotKeys,
			AppTokens:            translated.AppTokens,
			AutoInstall:          autoInstall,
			ImportSource:         source,
			PinnedManifests:      translated.ManifestIDs,
			PreservePins:         lock,
			LocalManifestFiles:   manifests,
			BlacklistedDepots:    parsed.BlacklistedDepots,
			IgnoreMetadataBudget: handoff.IgnoreMetadataBudgetFromEnv(),
		},
	}, nil
}

func metadataStatusHint(hubcapStatus, luaStatus, ryuuStatus, warning string) string {
	joined := strings.ToLower(hubcapStatus + " " + luaStatus + " " + ryuuStatus + " " + warning)
	switch {
	case strings.Contains(joined, "401"), strings.Contains(joined, "403"), strings.Contains(joined, "unauthorized"):
		return "A metadata key was rejected. Replace it with 'stm config set hubcap_key <KEY>', refresh the lua.tools session from Settings, or set a new Ryuu auth key with 'stm config set ryuu_key <KEY>'."
	case strings.Contains(joined, "429"), strings.Contains(joined, "rate limit"):
		return "A metadata provider is rate-limited. Cached data is used when available; retry later or use another provider."
	case strings.Contains(joined, "no session"), strings.Contains(joined, "session expired"):
		return "The lua.tools session is missing or expired. Log in from Settings with [l] or save a token."
	case strings.Contains(joined, "no auth key"), strings.Contains(joined, "auth key is not configured"):
		return "The Ryuu auth key is missing. Set one with 'stm config set ryuu_key <KEY>'."
	case strings.Contains(joined, "app token"):
		return "This manifest may need an app token. Import a Lua or zip source that includes AppTokens, then retry."
	}
	return ""
}

func renderPreflightReport(report preflight.Report) {
	checks := append(report.BySeverity(preflight.Blocking), report.BySeverity(preflight.Warning)...)
	if len(checks) == 0 {
		return
	}
	fmt.Printf("\n  %sSetup readiness:%s\n", ui.Bold, ui.Reset)
	for i, check := range checks {
		prefix := ui.Yellow + "!" + ui.Reset
		if check.Severity == preflight.Blocking {
			prefix = ui.Red + "x" + ui.Reset
		}
		fmt.Printf("  %s %d. %s%s%s\n", prefix, i+1, ui.Bold, check.Title, ui.Reset)
		fmt.Printf("       %s%s%s\n", ui.Subtext, check.Detail, ui.Reset)
		for _, action := range check.Actions {
			if action.Command != "" {
				fmt.Printf("       %s→ %s:%s %s%s%s\n", ui.Subtext, action.Label, ui.Reset, ui.Bold, action.Command, ui.Reset)
			}
			if action.URL != "" {
				fmt.Printf("         %s%s%s\n", ui.Subtext, action.URL, ui.Reset)
			}
		}
	}
	fmt.Println()
}

func runAddCommand(args []string) {
	if len(args) == 0 {
		ui.Fail("Usage: stm game add <appid|file.lua|bundle.zip> [--install] [--post] [--lock] [--provider hubcap|luatools|ryuu] [--no-provider-preflight] [--hubcap-lua|--hubcap-lua-base] [--branch <name>] [--library-only] [--allow-incomplete] [--strict]")
		os.Exit(1)
	}
	appIDStr := args[0]
	autoInstall := false
	postInstall := false
	lockOverride := -1
	overrideAppID := 0
	overrideName := ""
	metadataPriority := ""
	libraryOnly := false
	allowIncomplete := false
	strict := false
	noProviderPreflight := false
	hubcapMode := ""
	ryuuBranch := ""
	for i := 1; i < len(args); i++ {
		a := args[i]
		switch a {
		case "--install", "-i":
			autoInstall = true
		case "--post":
			postInstall = true
		case "--library-only":
			libraryOnly = true
		case "--allow-incomplete":
			allowIncomplete = true
		case "--strict":
			strict = true
		case "--no-provider-preflight":
			noProviderPreflight = true
		case "--hubcap-lua":
			hubcapMode = "lua"
		case "--hubcap-lua-base":
			hubcapMode = "lua-base"
		case "--branch":
			if i+1 >= len(args) {
				ui.Fail("--branch requires a value")
				os.Exit(1)
			}
			i++
			ryuuBranch = strings.TrimSpace(args[i])
		case "--lock":
			lockOverride = 1
		case "--no-lock":
			lockOverride = 0
		case "--provider":
			if i+1 >= len(args) {
				ui.Fail("--provider requires a value")
				os.Exit(1)
			}
			i++
			metadataPriority = config.NormalizeMetadataPriority(args[i])
			if metadataPriority == "" {
				ui.Fail(fmt.Sprintf("Invalid metadata provider: %s (use hubcap, luatools, or ryuu)", args[i]))
				os.Exit(1)
			}
		case "--appid":
			if i+1 >= len(args) {
				ui.Fail("--appid requires a value")
				os.Exit(1)
			}
			i++
			parsed, err := strconv.Atoi(args[i])
			if err != nil || parsed <= 0 {
				ui.Fail(fmt.Sprintf("Invalid AppID: %s", args[i]))
				os.Exit(1)
			}
			overrideAppID = parsed
		case "--name":
			if i+1 >= len(args) {
				ui.Fail("--name requires a value")
				os.Exit(1)
			}
			i++
			overrideName = args[i]
		}
	}
	if libraryOnly {
		autoInstall = false
		postInstall = false
	}

	var appID int
	var appName string
	var dlcs []int
	var dlcNames map[int]string
	var opts handoff.HandoffOptions
	var importNote string
	if isLuaImportPath(appIDStr) {
		prepared, err := prepareLuaImport(appIDStr, autoInstall, overrideAppID, overrideName, lockOverride)
		if err != nil {
			ui.Fail(fmt.Sprintf("Lua import failed: %v", err))
			os.Exit(1)
		}
		appID = prepared.appID
		appName = prepared.appName
		dlcs = prepared.dlcs
		dlcNames = prepared.dlcNames
		opts = prepared.opts
		importNote = prepared.note
	} else {
		parsed, err := strconv.Atoi(appIDStr)
		if err != nil || parsed <= 0 {
			ui.Fail(fmt.Sprintf("Invalid AppID: %s", appIDStr))
			os.Exit(1)
		}
		appID = parsed
		ui.Info(fmt.Sprintf("Fetching details for Steam App %d...", appID))
		info, err := fetchAppDetails(appID)
		appName = fmt.Sprintf("App %d", appID)
		if err != nil {
			if localName := metadata.ResolveAppName(appID); localName != "" {
				appName = localName
			} else {
				ui.Warn(fmt.Sprintf("App details unavailable: %v", err))
			}
			dlcs, dlcNames = fallbackDLCs(appID, nil)
		} else if info != nil {
			appName = strings.TrimSpace(info.Name)
			if appName == "" {
				appName = fmt.Sprintf("App %d", appID)
			}
			seen := make(map[int]bool)
			for _, id := range info.DLCAppIDs {
				if id <= 0 || id == appID || seen[id] {
					continue
				}
				seen[id] = true
				dlcs = append(dlcs, id)
			}
			dlcNames = make(map[int]string, len(dlcs))
			for id, name := range info.DLCNames {
				if seen[id] && strings.TrimSpace(name) != "" {
					dlcNames[id] = strings.TrimSpace(name)
				}
			}
			if len(dlcs) == 0 {
				ui.Info("Steam Store returned no DLC list; preserving cached DLC data.")
				dlcs, dlcNames = fallbackDLCs(appID, dlcNames)
			}
		}
		opts = handoff.HandoffOptions{
			AppID:                appID,
			AppName:              appName,
			DLCAppIDs:            dlcs,
			DLCDetails:           dlcNames,
			AutoInstall:          autoInstall,
			IgnoreMetadataBudget: handoff.IgnoreMetadataBudgetFromEnv(),
		}
	}

	opts.MetadataPriority = metadataPriority
	opts.NoProviderPreflight = noProviderPreflight
	opts.HubcapMode = hubcapMode
	opts.RyuuBranch = ryuuBranch
	if owned := config.FamilyOwnedAppIDs(); len(owned) > 0 {
		opts.OwnedAppIDs = make(map[int]bool)
		for id := range owned {
			opts.OwnedAppIDs[id] = true
		}
	}
	ui.Header(fmt.Sprintf("Adding %s (%d)", appName, appID))
	if opts.OwnedAppIDs[appID] {
		ui.Info("This game is owned or family-shared; it will not be added to SLSsteam AdditionalApps.")
	}
	if len(dlcs) > 0 {
		ui.Row("Included DLCs", fmt.Sprintf("%d child packages", len(dlcs)))
	}
	if budget := metadata.RefreshBudgetCounts(); len(budget) > 0 {
		fmt.Printf("     %sMetadata budget before:%s Hubcap %d/%d, lua.tools %d/%d, Ryuu %d/%d\n",
			ui.Subtext, ui.Reset, budget["hubcap"], metadata.DailyRefreshLimitFor(config.MetadataPriorityHubcap),
			budget["luatools"], metadata.DailyRefreshLimitFor(config.MetadataPriorityLuaTools),
			budget["ryuu"], metadata.DailyRefreshLimitFor(config.MetadataPriorityRyuu))
	}

	readiness := preflight.Evaluate(preflight.Options{
		AppID:            appID,
		AutoInstall:      autoInstall,
		LibraryOnly:      libraryOnly,
		MetadataPriority: metadataPriority,
		DepotKeys:        opts.DepotKeys,
		ManifestIDs:      opts.ManifestIDs,
		SelectedDepots:   opts.SelectedDepots,
	})
	renderPreflightReport(readiness)
	if strict && (readiness.HasBlocking() || len(readiness.BySeverity(preflight.Warning)) > 0) {
		ui.Fail("Strict setup check failed; no changes were staged.")
		ui.Footer()
		fmt.Println()
		os.Exit(2)
	}
	if autoInstall && readiness.HasBlocking() {
		if !allowIncomplete {
			ui.Fail("Setup incomplete; native install was not started.")
			ui.Footer()
			fmt.Println()
			os.Exit(2)
		}
		ui.Warn("Continuing despite blocking setup issues because --allow-incomplete was set.")
	}
	metadataOnly := false
	if !autoInstall {
		for _, check := range readiness.Checks {
			if check.ID == "metadata.providers" && check.Severity != preflight.Info {
				metadataOnly = true
				break
			}
		}
	}

	warnLargeBaseDepots(appID, metadata.ResolveDepotCatalog(appID), opts.SelectedDepots)
	res, err := handoff.PerformHandoff(opts)
	if err != nil {
		ui.Fail(fmt.Sprintf("Handoff failed for AppID %d: %v", appID, err))
		ui.Footer()
		fmt.Println()
		os.Exit(1)
	}
	if res == nil {
		ui.Fail(fmt.Sprintf("Handoff failed for AppID %d: no result returned", appID))
		ui.Footer()
		fmt.Println()
		os.Exit(1)
	}
	ui.Footer()
	if importNote != "" {
		fmt.Printf("     %sImport:%s %s\n", ui.Subtext, ui.Reset, importNote)
	}
	if res.MetadataPriority != "" {
		fmt.Printf("     %sMetadata priority:%s %s\n", ui.Subtext, ui.Reset, res.MetadataPriority)
	}
	if res.HubcapStatus != "" {
		fmt.Printf("     %sHubcap: %s%s\n", ui.Subtext, res.HubcapStatus, ui.Reset)
	}
	if res.LuaToolsStatus != "" {
		fmt.Printf("     %slua.tools: %s%s\n", ui.Subtext, res.LuaToolsStatus, ui.Reset)
	}
	if res.RyuuStatus != "" {
		fmt.Printf("     %sRyuu: %s%s\n", ui.Subtext, res.RyuuStatus, ui.Reset)
	}
	if res.MetadataFallback != "" {
		fmt.Printf("     %sFallback:%s %s\n", ui.Subtext, ui.Reset, res.MetadataFallback)
	}
	if hint := metadataStatusHint(res.HubcapStatus, res.LuaToolsStatus, res.RyuuStatus, res.MetadataWarning); hint != "" {
		ui.Info(hint)
	}
	if res.MetadataWarning != "" {
		ui.Warn(res.MetadataWarning)
	}
	if len(res.MissingDepots) > 0 {
		ui.Warn(fmt.Sprintf("Depots without a usable key or manifest: %v", res.MissingDepots))
		ui.Info("DLC-defined depots may need their own keys and manifests. Import a Lua/zip source that includes them or check the other metadata provider.")
	}
	sources := res.DLCSources
	fmt.Printf("     %sDLC sources:%s store=%d lua=%d state=%d config=%d final=%d\n",
		ui.Subtext, ui.Reset, sources["store"], sources["lua"], sources["state"], sources["config"], sources["final"])
	fmt.Printf("     %sStaged:%s config=%t install=%t\n", ui.Subtext, ui.Reset, res.ConfigSaved, res.PipeSent)
	if budget := metadata.RefreshBudgetCounts(); len(budget) > 0 {
		fmt.Printf("     %sMetadata budget:%s Hubcap %d/%d, lua.tools %d/%d, Ryuu %d/%d\n",
			ui.Subtext, ui.Reset, budget["hubcap"], metadata.DailyRefreshLimitFor(config.MetadataPriorityHubcap),
			budget["luatools"], metadata.DailyRefreshLimitFor(config.MetadataPriorityLuaTools),
			budget["ryuu"], metadata.DailyRefreshLimitFor(config.MetadataPriorityRyuu))
	}
	installFailed := false
	installComplete := false
	installStarted := false
	switch {
	case res.AutoInstall && len(res.AssuranceIssues) > 0:
		ui.Fail("Setup incomplete; native install was not sent.")
		installFailed = true
	case res.AutoInstall && !res.PipeSent:
		ui.Fail("Native install command could not be sent to Steam.")
		ui.Info("Depots, keys and manifests were staged; retry with Steam running.")
		installFailed = true
	case res.AutoInstall:
		status, err := handoff.WaitForNativeInstall(appID, 30*time.Second)
		if err != nil {
			ui.Fail(fmt.Sprintf("Native install did not start: %v", err))
			ui.Info("Depots, keys and manifests were staged; retry with Steam running.")
			installFailed = true
		} else if status.Complete {
			installComplete = true
			ui.Pass("✓ Game added and fully installed in Steam!")
		} else if status.Started {
			installStarted = true
			ui.Pass("✓ Game added and native download started in Steam!")
		} else {
			ui.Warn("Game added, but Steam has not started the download yet.")
			ui.Info("Check 'stm game verify <appid>' or Steam's downloads list before treating this as installed.")
			installFailed = true
		}
	default:
		if metadataOnly {
			ui.Warn("Game unlocked in Steam Library only; no depot metadata was staged.")
			ui.Info("Configure Hubcap, lua.tools, or Ryuu, then re-run this command to enable a native download.")
		} else {
			ui.Pass("✓ Game added and unlocked in Steam Library!")
			fmt.Printf("     %sOpen Steam to view and click 'Install'.%s\n", ui.Subtext, ui.Reset)
		}
	}

	stateStatus, stateErr := handoff.InstallStatus(appID)
	downloadState, installed := installStateFromStatus(stateStatus, stateErr)
	saves := assurance.CheckSaves()
	achievements := assurance.CheckAchievementsWithSkips(appID, res.DLCAppIDs, res.AchievementSkips)
	if err := appstate.Upsert(recordFromChecks(appID, appName, downloadState, installed, saves, achievements)); err != nil {
		ui.Warn(fmt.Sprintf("Could not persist app state: %v", err))
	}

	if res.MRCsResolved > 0 {
		fmt.Printf("     %sResolved %d manifest request code(s) for native downloads.%s\n", ui.Subtext, res.MRCsResolved, ui.Reset)
	}
	if res.PluginsChanged > 0 {
		fmt.Printf("     %sUpdated %d native download plugin(s); restart Steam before installing if it was already running.%s\n", ui.Subtext, res.PluginsChanged, ui.Reset)
	}
	if res.AutoInstall {
		if res.SavesReady {
			ui.Pass("Saves: CloudRedirect is ready for this game.")
		} else {
			ui.Fail("Saves: CloudRedirect is not ready; full install guarantee failed.")
		}
	} else {
		fmt.Printf("     %sSaves: CloudRedirect is checked when you install.%s\n", ui.Subtext, ui.Reset)
	}
	if res.AchievementsReady {
		if config.GetSteamAPIKey() == "" && assurance.SLSsteamSchemaFetchEnabled() {
			ui.Info("Achievements: SLSsteam will fetch schemas at game launch.")
		} else {
			ui.Pass("Achievements: schema and stats files are ready.")
		}
	} else {
		ui.Fail("Achievements: schema or stats files are missing; full setup failed.")
	}
	if len(res.AssuranceIssues) > 0 {
		for _, issue := range res.AssuranceIssues {
			ui.Warn(fmt.Sprintf("   - %s", issue))
		}
		fmt.Printf("     %sFix the issues above, then re-run 'stm game add %d --install'.%s\n", ui.Subtext, appID, ui.Reset)
		fmt.Println()
		os.Exit(2)
	}
	if installFailed {
		os.Exit(3)
	}

	postFailed := false
	if postInstall && !autoInstall {
		ui.Info("Post-install tasks skipped; use 'stm game post <appid>' after installing.")
	} else if postInstall && installComplete {
		result, err := postinstall.Run(postinstall.Options{
			AppID:            appID,
			RefreshShortcuts: true,
		})
		for _, task := range result.Tasks {
			ui.Pass(task)
		}
		if err != nil {
			ui.Fail(err.Error())
			postFailed = true
		}
	} else if postInstall && installStarted {
		ui.Info("Download still running; run 'stm game post <appid>' once Steam finishes.")
	}
	if postFailed {
		os.Exit(4)
	}
	fmt.Println()
}
