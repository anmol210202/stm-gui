package main

import (
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"

	"stm/internal/config"
	"stm/internal/depotplan"
	"stm/internal/handoff"
	"stm/internal/install"
	"stm/internal/metadata"
	"stm/internal/ui"
)

func runMetadataCommand(args []string) {
	if len(args) == 0 {
		fmt.Println("Usage: stm metadata <status|contents|audit|explain|updates|manifest|request|request-update|request-branch> [args]")
		return
	}
	switch args[0] {
	case "status", "dashboard":
		runMetadataStatusCommand()
	case "contents":
		runMetadataContentsCommand(args[1:])
	case "audit":
		runMetadataAuditCommand()
	case "updates":
		runUpdatesCommand(args[1:])
	case "manifest":
		runManifestCommand(args[1:])
	case "explain":
		runMetadataExplainCommand(args[1:])
	case "request":
		runMetadataRequestCommand(args[1:], "request")
	case "request-update", "update":
		runMetadataRequestCommand(args[1:], "update")
	case "request-branch", "branch":
		runMetadataRequestCommand(args[1:], "branch")
	case "help", "-h", "--help":
		fmt.Println("Usage: stm metadata <status|contents|audit|explain|updates|manifest|request|request-update|request-branch> [args]")
		fmt.Println("  status                         Show provider health, quotas, and key state")
		fmt.Println("  contents <appid>               List depots inside a Hubcap manifest without downloading")
		fmt.Println("  audit                          Compare managed apps with stored Hubcap snapshots")
		fmt.Println("  updates [--all]                List changed Hubcap manifests")
		fmt.Println("  manifest repair <appid> ...    Generate one depot manifest")
		fmt.Println("  explain <appid>                Explain provider and depot coverage")
		fmt.Println("  request <appid>                Ask Ryuu to add a game")
		fmt.Println("  request-update <appid> [--branch B]  Ask Ryuu to refresh a game")
		fmt.Println("  request-branch <appid> --branch B    Ask Ryuu to add a branch")
	default:
		ui.Fail(fmt.Sprintf("Unknown metadata command: %s", args[0]))
		os.Exit(1)
	}
}

func runMetadataStatusCommand() {
	ui.Header("Metadata Provider Status")
	budget := metadata.RefreshBudgetCounts()
	if config.GetHubcapKey() == "" {
		ui.Row("Hubcap", "not configured")
	} else {
		if health, err := metadata.FetchHubcapHealth(); err == nil {
			ui.Row("Hubcap Health", health.Status)
		} else {
			ui.Row("Hubcap Health", fmt.Sprintf("unavailable: %v", err))
		}
		if stats, err := metadata.FetchHubcapAccountStats(); err == nil {
			ui.Row("Hubcap Usage", fmt.Sprintf("%d/%d (role %d, custom %d)", stats.DailyUsage, stats.DailyLimit, stats.RoleDailyLimit, stats.CustomAPILimit))
			ui.Row("Hubcap Key Expires", stats.KeyExpiresAt)
			ui.Row("Hubcap Can Request", yesNo(stats.CanMakeRequests))
		}
		if usage, err := metadata.FetchHubcapGenerationUsage(); err == nil {
			ui.Row("Hubcap Generation", fmt.Sprintf("single %d/%d, bundle %d/%d, workshop %d/%d", usage.Single.Usage, usage.Single.Limit, usage.Bundle.Usage, usage.Bundle.Limit, usage.Workshop.Usage, usage.Workshop.Limit))
			ui.Row("Hubcap Steam Service", yesNo(usage.SteamServiceReady))
		}
		ui.Row("Hubcap Budget Mode", config.GetHubcapBudgetMode())
		hubcapBudgetDetail := fmt.Sprintf("%d/%d", budget["hubcap"], metadata.DailyRefreshLimitFor(config.MetadataPriorityHubcap))
		if config.GetHubcapBudgetMode() != config.HubcapBudgetLocal {
			hubcapBudgetDetail += " (server reserve 2)"
		}
		ui.Row("Hubcap Local Budget", hubcapBudgetDetail)
	}
	if metadata.LuaToolsSessionAvailable() {
		ui.Row("lua.tools", "configured")
	} else {
		ui.Row("lua.tools", "not configured")
	}
	ui.Row("lua.tools Local Budget", fmt.Sprintf("%d/%d", budget["luatools"], metadata.DailyRefreshLimitFor(config.MetadataPriorityLuaTools)))
	if config.GetRyuuKey() != "" {
		ui.Row("Ryuu", "configured")
	} else {
		ui.Row("Ryuu", "not configured")
	}
	ui.Row("Ryuu Local Budget", fmt.Sprintf("%d/%d", budget["ryuu"], metadata.DailyRefreshLimitFor(config.MetadataPriorityRyuu)))
	ui.Row("Metadata Priority", config.GetMetadataPriority())
	ui.Footer()
	fmt.Println()
}

func runMetadataContentsCommand(args []string) {
	if len(args) == 0 {
		ui.Fail("Usage: stm metadata contents <appid>")
		os.Exit(1)
	}
	appID, err := strconv.Atoi(args[0])
	if err != nil || appID <= 0 {
		ui.Fail(fmt.Sprintf("Invalid AppID: %s", args[0]))
		os.Exit(1)
	}
	contents, err := metadata.FetchHubcapManifestContents(appID)
	if err != nil {
		ui.Fail(fmt.Sprintf("Hubcap contents lookup failed: %v", err))
		os.Exit(1)
	}
	ui.Header(fmt.Sprintf("Hubcap Manifest Contents: %d", appID))
	ui.Row("ZIP Exists", yesNo(contents.ZipExists))
	ui.Row("Manifests", strconv.Itoa(contents.ManifestCount))
	ui.Row("Last Modified", contents.LastModified)
	for _, item := range contents.Manifests {
		ui.Row("Depot "+item.DepotID, fmt.Sprintf("manifest %s  %s", item.ManifestID, item.Filename))
	}
	ui.Footer()
	fmt.Println()
}

func runMetadataAuditCommand() {
	if config.GetHubcapKey() == "" {
		ui.Fail("Hubcap API key is not configured")
		os.Exit(1)
	}
	apps, err := handoff.ListUnlockedApps()
	if err != nil {
		ui.Fail(fmt.Sprintf("Could not read managed apps: %v", err))
		os.Exit(1)
	}
	if len(apps) == 0 {
		ui.Info("No managed apps to audit.")
		return
	}
	updates := metadata.CheckHubcapUpdates(apps)
	ui.Header("Hubcap Manifest Audit")
	changed := 0
	for _, update := range updates {
		if update.Status == "changed" || update.Status == "new" {
			changed++
		}
		ui.Row(fmt.Sprintf("AppID %d", update.AppID), fmt.Sprintf("%s — %s", update.Status, metadata.HubcapUpdateSummary(update)))
	}
	ui.Row("Changed/New", fmt.Sprintf("%d/%d", changed, len(updates)))
	ui.Footer()
	fmt.Println()
}

func runUpdatesCommand(args []string) {
	if config.GetHubcapKey() == "" {
		ui.Fail("Hubcap API key is not configured")
		os.Exit(1)
	}
	showAll := false
	for _, arg := range args {
		if arg == "--all" || arg == "-a" {
			showAll = true
		}
	}
	apps, err := handoff.ListUnlockedApps()
	if err != nil {
		ui.Fail(fmt.Sprintf("Could not read managed apps: %v", err))
		os.Exit(1)
	}
	if len(apps) == 0 {
		ui.Info("No managed apps to check.")
		return
	}
	updates := metadata.CheckHubcapUpdates(apps)
	ui.Header("Hubcap Manifest Updates")
	printed := 0
	for _, update := range updates {
		if !showAll && update.Status != "changed" && update.Status != "error" {
			continue
		}
		printed++
		ui.Row(fmt.Sprintf("AppID %d", update.AppID), fmt.Sprintf("%s — %s", metadata.HubcapUpdateSummary(update), update.Name))
	}
	if printed == 0 {
		newBaselines := 0
		for _, update := range updates {
			if update.Status == "new" {
				newBaselines++
			}
		}
		if newBaselines > 0 {
			ui.Info(fmt.Sprintf("No changed Hubcap manifests. Stored %d new baseline(s) for future checks.", newBaselines))
		} else {
			ui.Info("No new Hubcap manifests.")
		}
	}
	ui.Info("Run 'stm metadata updates --all' to include unchanged and missing apps.")
	ui.Footer()
	fmt.Println()
}

func runMetadataExplainCommand(args []string) {
	if len(args) == 0 {
		ui.Fail("Usage: stm metadata explain <appid>")
		os.Exit(1)
	}
	appID, err := strconv.Atoi(args[0])
	if err != nil || appID <= 0 {
		ui.Fail(fmt.Sprintf("Invalid AppID: %s", args[0]))
		os.Exit(1)
	}
	plan := depotplan.Load(appID, nil, runtime.GOOS)
	ui.Header(fmt.Sprintf("Metadata Explanation: %d", appID))
	ui.Row("Priority", config.GetMetadataPriority())
	ui.Row("Order", strings.Join(config.MetadataProviderOrder(config.GetMetadataPriority()), " -> "))
	if config.GetHubcapKey() != "" {
		if status, err := metadata.FetchHubcapAppStatus(appID); err == nil {
			ui.Row("Hubcap Status", status.Status)
			ui.Row("Hubcap Manifest", yesNo(status.ManifestFileExists))
			ui.Row("Hubcap Needs Update", yesNo(status.NeedsUpdate))
			if status.UpdateReason != "" {
				ui.Row("Hubcap Update Reason", status.UpdateReason)
			}
			ui.Row("Hubcap File Age", fmt.Sprintf("%.1f days", status.FileAgeDays))
		} else {
			ui.Row("Hubcap Status", fmt.Sprintf("unavailable: %v", err))
		}
		if contents, err := metadata.FetchHubcapManifestContents(appID); err == nil {
			covered := make([]string, 0, len(contents.Manifests))
			for _, item := range contents.Manifests {
				covered = append(covered, item.DepotID)
			}
			ui.Row("Hubcap Depots", strings.Join(covered, ", "))
		}
	}
	for _, depot := range plan.Depots {
		if depot.Disabled || depot.Selected {
			source := "missing"
			if depot.Key.Available() {
				source = string(depot.Key.Source)
			}
			ui.Row(fmt.Sprintf("Depot %d", depot.ID), fmt.Sprintf("selected=%t key=%s manifest=%t", depot.Selected, source, depot.Manifest.Available()))
		}
	}
	for _, warning := range plan.Warnings {
		ui.Warn(warning)
	}
	ui.Footer()
	fmt.Println()
}

func runMetadataRequestCommand(args []string, kind string) {
	if len(args) == 0 {
		ui.Fail("Usage: stm metadata request <appid>")
		os.Exit(1)
	}
	appID, err := strconv.Atoi(args[0])
	if err != nil || appID <= 0 {
		ui.Fail(fmt.Sprintf("Invalid AppID: %s", args[0]))
		os.Exit(1)
	}
	branch := ""
	for i := 1; i < len(args); i++ {
		if args[i] == "--branch" && i+1 < len(args) {
			i++
			branch = strings.TrimSpace(args[i])
		}
	}
	var result string
	switch kind {
	case "request":
		result, err = metadata.RequestRyuuGame(appID)
	case "update":
		result, err = metadata.RequestRyuuUpdate(appID, branch)
	case "branch":
		result, err = metadata.RequestRyuuBranch(appID, branch)
	}
	if err != nil {
		ui.Fail(fmt.Sprintf("Ryuu request failed: %v", err))
		os.Exit(1)
	}
	ui.Header("Ryuu Request")
	ui.Row("AppID", strconv.Itoa(appID))
	ui.Row("Response", result)
	ui.Info("Ryuu may take time to process the request. This endpoint's quota behavior is not documented.")
	ui.Footer()
	fmt.Println()
}

func runManifestCommand(args []string) {
	if len(args) < 2 || args[0] != "repair" {
		fmt.Println("Usage: stm metadata manifest repair <appid> --depot <depotID> [--manifest <gid>]")
		return
	}
	appID, err := strconv.Atoi(args[1])
	if err != nil || appID <= 0 {
		ui.Fail(fmt.Sprintf("Invalid AppID: %s", args[1]))
		os.Exit(1)
	}
	depotID := 0
	manifestID := ""
	for i := 2; i < len(args); i++ {
		switch args[i] {
		case "--depot":
			if i+1 >= len(args) {
				ui.Fail("--depot requires a value")
				os.Exit(1)
			}
			i++
			depotID, err = strconv.Atoi(args[i])
			if err != nil || depotID <= 0 {
				ui.Fail(fmt.Sprintf("Invalid depot ID: %s", args[i]))
				os.Exit(1)
			}
		case "--manifest":
			if i+1 >= len(args) {
				ui.Fail("--manifest requires a value")
				os.Exit(1)
			}
			i++
			manifestID = strings.TrimSpace(args[i])
		default:
			ui.Fail(fmt.Sprintf("Unknown manifest flag: %s", args[i]))
			os.Exit(1)
		}
	}
	if depotID <= 0 {
		ui.Fail("--depot is required")
		os.Exit(1)
	}
	if manifestID == "" {
		for _, path := range install.GetSLSsteamConfigPaths() {
			data, readErr := os.ReadFile(path)
			if readErr != nil {
				continue
			}
			if value, ok := install.ParseSLSConfig(string(data)).GetMapEntry("ManifestIds", strconv.Itoa(depotID)); ok {
				manifestID = strings.TrimSpace(value)
			}
			break
		}
	}
	if manifestID == "" {
		ui.Fail("No manifest ID configured for that depot; pass --manifest <gid>")
		os.Exit(1)
	}

	ui.Header("Manifest Repair")
	ui.Row("AppID", strconv.Itoa(appID))
	ui.Row("Depot", strconv.Itoa(depotID))
	ui.Row("Manifest", manifestID)
	if usage, usageErr := metadata.FetchHubcapGenerationUsage(); usageErr == nil {
		ui.Row("Generation Quota", fmt.Sprintf("%d/%d singles remaining %d", usage.Single.Usage, usage.Single.Limit, usage.Single.Remaining))
	}
	data, err := metadata.FetchHubcapGeneratedManifest(depotID, manifestID)
	if err != nil {
		ui.Fail(fmt.Sprintf("Manifest generation failed: %v", err))
		os.Exit(1)
	}
	written := handoff.SaveManifestToDepotCache(depotID, manifestID, data)
	if written == 0 {
		ui.Fail("Generated manifest could not be written to any Steam depot cache directory")
		os.Exit(1)
	}
	if cfgPath, cfgErr := handoff.ResolveConfigFile(); cfgErr == nil {
		if content, readErr := os.ReadFile(cfgPath); readErr == nil {
			mgr := install.ParseSLSConfig(string(content))
			if mgr.SetMapEntry("ManifestIds", strconv.Itoa(depotID), manifestID) {
				if saveErr := mgr.SaveWithBackup(cfgPath); saveErr != nil {
					ui.Warn(fmt.Sprintf("Manifest seeded but could not be pinned: %v", saveErr))
				} else {
					ui.Pass(fmt.Sprintf("Pinned depot %d to manifest %s.", depotID, manifestID))
				}
			}
		}
	}
	ui.Pass(fmt.Sprintf("Generated and seeded manifest for depot %d into %d cache location(s).", depotID, written))
	ui.Footer()
	fmt.Println()
}
