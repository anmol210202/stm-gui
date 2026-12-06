package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"stm/internal/cloud"
	"stm/internal/cloudready"
	"stm/internal/config"
	"stm/internal/handoff"
	"stm/internal/metadata"
	"stm/internal/steam"
	"stm/internal/ui"
)

func parseCloudViewArgs(args []string) (cloudViewOptions, error) {
	opts := cloudViewOptions{}
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--wait", "--refresh":
			opts.wait = true
		case "--no-scan":
			opts.noScan = true
		case "--timeout":
			if i+1 >= len(args) {
				return opts, fmt.Errorf("--timeout requires a duration")
			}
			i++
			value, err := time.ParseDuration(args[i])
			if err != nil || value <= 0 {
				return opts, fmt.Errorf("invalid --timeout duration %q", args[i])
			}
			opts.timeout = value
		default:
			return opts, fmt.Errorf("unknown cloud option %q", args[i])
		}
	}
	return opts, nil
}

func scanCloudApps(timeout time.Duration) (*cloud.CloudScanResult, error) {
	if timeout > 0 {
		return cloud.ScanCloudAppsWithTimeout(timeout)
	}
	return cloud.ScanCloudApps()
}

func cloudScanIsStale(status *cloud.CloudStatus) bool {
	if status == nil || status.ScannedAt == "" {
		return true
	}
	scanned, err := time.Parse(time.RFC3339, status.ScannedAt)
	if err != nil {
		return true
	}
	return time.Since(scanned) > 10*time.Minute
}

var startBackgroundCloudScan = func() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, "cloud", "scan")
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

func prepareCloudView(args []string) (*cloud.CloudStatus, cloudViewOptions, error) {
	opts, err := parseCloudViewArgs(args)
	if err != nil {
		return nil, opts, err
	}
	status, err := cloud.GetCloudStatus()
	if err != nil {
		return nil, opts, err
	}
	if opts.wait {
		if _, err := scanCloudApps(opts.timeout); err != nil && err != cloud.ErrScanInProgress {
			ui.Warn(fmt.Sprintf("Remote cloud scan failed: %v", err))
		}
		fresh, err := cloud.GetCloudStatus()
		return fresh, opts, err
	}
	if !opts.noScan && status.Authenticated && cloudScanIsStale(status) {
		if err := startBackgroundCloudScan(); err == nil {
			status.ScanState = "scanning"
			ui.Info("Remote cloud scan started in background.")
		}
	}
	return status, opts, nil
}

func showCloudStatus(args ...string) {
	status, opts, err := prepareCloudView(args)
	if err != nil {
		ui.Fail(fmt.Sprintf("Failed to inspect cloud saves: %v", err))
		os.Exit(1)
	}

	ui.Header("Cloud Saves Status")
	authValue := ui.Red + "NO" + ui.Reset
	if status.Authenticated {
		authValue = ui.Green + "YES" + ui.Reset
	}
	ui.Row("Remote Provider", status.Provider)
	ui.Row("Authenticated", authValue)
	ui.Row("Cloud Apps", strconv.Itoa(len(status.Apps)))
	ui.Row("Remote Scan", status.ScanState)
	if status.ScannedAt != "" {
		ui.Row("Last Scanned", status.ScannedAt)
	}
	ui.Row("Storage Root", status.StorageRoot)
	ui.Row("CLI Path", status.CLIPath)
	ui.Row("CLI Installed", strconv.FormatBool(status.CLIInstalled))
	ui.Row("Account ID", status.AccountID)
	ui.Row("Last Checked", status.LastChecked)
	if !status.CLIInstalled {
		ui.Warn("CloudRedirect CLI is not installed; run 'stm system install' to deploy it.")
	} else if !status.Authenticated {
		ui.Warn("Cloud provider is not authenticated; cloud saves are unavailable.")
	} else if status.ScanState == "scanning" {
		ui.Info("Remote scan is running in the background; showing cached data.")
	} else if status.ScanState == "missing" {
		switch {
		case opts.noScan:
			ui.Info("No cached remote scan yet. Run 'stm cloud status --wait' to refresh.")
		case opts.wait:
			ui.Info("Remote scan did not complete; no cached apps are available.")
		default:
			ui.Info("No cached remote scan yet. Run 'stm cloud status --wait' to refresh.")
		}
	}
	ui.Footer()
	fmt.Println()
}

func showCloudApps(args ...string) {
	status, _, err := prepareCloudView(args)
	if err != nil {
		ui.Fail(fmt.Sprintf("Failed to list cloud saves: %v", err))
		os.Exit(1)
	}

	ui.Header("Cloud Saves Library")
	ui.Row("Remote Provider", status.Provider)
	ui.Row("Authenticated", strconv.FormatBool(status.Authenticated))
	ui.Row("Remote Scan", status.ScanState)
	if status.ScannedAt != "" {
		ui.Row("Last Scanned", status.ScannedAt)
	}
	if !status.CLIInstalled {
		ui.Warn("CloudRedirect CLI is not installed; run 'stm system install' to deploy it.")
	} else if !status.Authenticated {
		ui.Warn("Cloud provider is not authenticated; run 'stm cloud auth <gdrive|onedrive>'.")
	} else if status.ScanState == "scanning" {
		ui.Info("Remote scan is running in the background; showing cached data.")
	} else if len(status.Apps) == 0 {
		ui.Info("No cloud save entries found for the current provider.")
	} else {
		fmt.Println()
		for _, app := range status.Apps {
			fmt.Printf("  %s%-10d %s%s\n", ui.Cyan, app.AppID, app.Name, ui.Reset)
		}
	}
	ui.Footer()
	fmt.Println()
}

func runCloudLoginCommand(args []string) {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		fmt.Println("Usage: stm cloud auth <gdrive|onedrive>")
		fmt.Println("  Opens the provider's OAuth page and stores a CloudRedirect refresh token.")
		fmt.Println("  No Steam client or in-game menu is required.")
		return
	}
	if len(args) != 1 || strings.HasPrefix(args[0], "-") {
		ui.Fail("Usage: stm cloud auth <gdrive|onedrive>")
		os.Exit(1)
	}

	fmt.Println("Complete the sign-in in your browser. This can take up to five minutes.")
	result, err := cloud.LoginWithDeps(args[0], cloud.LoginDeps{
		OnAuthURL: func(authURL string) {
			fmt.Println("If the browser does not open, paste this URL:")
			fmt.Println(authURL)
			fmt.Println()
		},
	})
	if err != nil {
		ui.Fail(fmt.Sprintf("CloudRedirect login failed: %v", err))
		os.Exit(1)
	}

	ui.Header("CloudRedirect Login")
	ui.Row("Provider", result.Provider)
	ui.Row("Token File", result.TokenPath)
	ui.Row("Browser Opened", strconv.FormatBool(result.BrowserOpened))
	authenticated, _, authErr := cloud.GetAuthStatus(result.Provider)
	if authErr != nil {
		ui.Warn(fmt.Sprintf("Token written, but auth-status could not be checked: %v", authErr))
	} else {
		authValue := ui.Red + "NO" + ui.Reset
		if authenticated {
			authValue = ui.Green + "YES" + ui.Reset
		}
		ui.Row("Authenticated", authValue)
	}
	ui.Footer()
	fmt.Println()
}

func runCloudLogoutCommand(args []string) {
	all := false
	provider := ""
	for _, arg := range args {
		switch {
		case arg == "--all":
			all = true
		case arg == "--help" || arg == "-h":
			fmt.Println("Usage: stm cloud logout [gdrive|onedrive] [--all]")
			fmt.Println("  Removes the local CloudRedirect token and matching provider config.")
			fmt.Println("  Local saves and storage are left untouched.")
			return
		case strings.HasPrefix(arg, "-"):
			ui.Fail(fmt.Sprintf("Unknown logout flag: %s", arg))
			os.Exit(1)
		default:
			if provider != "" {
				ui.Fail("Usage: stm cloud logout [gdrive|onedrive] [--all]")
				os.Exit(1)
			}
			provider = arg
		}
	}
	if all && provider != "" {
		ui.Fail("Use either --all or a provider, not both")
		os.Exit(1)
	}

	ui.Header("CloudRedirect Logout")
	var results []*cloud.LogoutResult
	var err error
	if all {
		results, err = cloud.LogoutAll()
		if err == nil && len(results) == 0 {
			ui.Info("No cloud provider credentials are configured.")
			ui.Footer()
			fmt.Println()
			return
		}
	} else {
		if provider == "" {
			cfg, cfgErr := cloud.GetCloudConfig()
			if cfgErr == nil {
				provider = cloud.CloudSyncProvider(cfg)
			}
			if provider == "" {
				ui.Fail("No remote provider is configured; specify gdrive or onedrive")
				ui.Footer()
				fmt.Println()
				os.Exit(1)
			}
		}
		result, logoutErr := cloud.Logout(provider)
		err = logoutErr
		if result != nil {
			results = append(results, result)
		}
	}
	if err != nil {
		ui.Fail(fmt.Sprintf("Cloud logout failed: %v", err))
		ui.Footer()
		fmt.Println()
		os.Exit(1)
	}

	for _, result := range results {
		if result == nil {
			continue
		}
		ui.Row("Provider", result.Provider)
		ui.Row("Token File", result.TokenPath)
		ui.Row("Local Token Removed", yesNo(result.TokenRemoved))
		ui.Row("Provider Revocation", yesNo(result.Revoked))
		if result.RevokeError != "" {
			ui.Warn(fmt.Sprintf("Provider revocation failed: %s", result.RevokeError))
		}
		if len(result.RemainingProviders) > 0 {
			ui.Row("Remaining Providers", strings.Join(result.RemainingProviders, ", "))
		}
		if result.Provider == "onedrive" {
			ui.Info("OneDrive does not expose a local revocation endpoint; remove the app's consent manually if needed.")
		}
	}
	ui.Pass("Local cloud credentials removed. Saves and storage were not touched.")
	ui.Footer()
	fmt.Println()
}

func runCloudExcludeCommand(args []string) {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		fmt.Println("Usage: stm cloud exclude <appid> [appid...]")
		fmt.Println("  Removes base AppIDs from SLSsteam AdditionalApps so CloudRedirect")
		fmt.Println("  leaves owned or family-shared games on normal Steam Cloud.")
		fmt.Println("  DLC AppIDs, depots, keys, and manifests are preserved.")
		return
	}
	appIDs := make([]int, 0, len(args))
	for _, arg := range args {
		appID, err := strconv.Atoi(strings.TrimSpace(arg))
		if err != nil || appID <= 0 {
			ui.Fail(fmt.Sprintf("Invalid AppID: %s", arg))
			os.Exit(1)
		}
		appIDs = append(appIDs, appID)
	}

	removed, err := handoff.ExcludeFromCloudMany(appIDs)
	if err != nil {
		ui.Fail(fmt.Sprintf("Cloud exclude failed: %v", err))
		os.Exit(1)
	}
	if removed == 0 {
		ui.Info("None of those AppIDs are in AdditionalApps; nothing to change.")
		return
	}

	ui.Header("CloudRedirect Exclude")
	ui.Row("Removed", fmt.Sprintf("%d AppID(s)", removed))
	ui.Pass("Removed from SLSsteam AdditionalApps; DLC entries and depot metadata were preserved.")
	ui.Info("Restart Steam so CloudRedirect drops the apps from its namespace.")
	fmt.Println()
}

func runCloudExcludeOwnedCommand(args []string) {
	webToken := strings.TrimSpace(os.Getenv("STM_STEAM_WEBAPI_TOKEN"))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--help" || arg == "-h":
			fmt.Println("Usage: stm cloud exclude-owned [--token <steam_webapi_token>]")
			fmt.Println("  Removes owned and family-shared AppIDs from AdditionalApps.")
			fmt.Println("  A Store webapi_token is required to include private family profiles.")
			return
		case arg == "--token":
			if i+1 >= len(args) || strings.HasPrefix(args[i+1], "--") {
				ui.Fail("--token requires a value")
				os.Exit(1)
			}
			i++
			webToken = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--token="):
			webToken = strings.TrimSpace(strings.TrimPrefix(arg, "--token="))
		default:
			ui.Fail(fmt.Sprintf("Unknown exclude-owned flag: %s", arg))
			os.Exit(1)
		}
	}

	games := make(map[int]string)
	accounts := []uint32(nil)
	if apiKey := config.GetSteamAPIKey(); apiKey != "" {
		owned, ids := steam.FamilyOwnedGames(apiKey)
		accounts = ids
		for appID, name := range owned {
			games[appID] = name
		}
	}
	if webToken != "" {
		shared, err := steam.FamilySharedGames(webToken)
		if err != nil {
			ui.Fail(fmt.Sprintf("Steam Family lookup failed: %v", err))
			os.Exit(1)
		}
		for appID, name := range shared {
			games[appID] = name
		}
	}
	if len(games) == 0 {
		ui.Fail("No owned or family-shared games were returned.")
		ui.Info("Set a Steam Web API key, or pass --token with a Store webapi_token for private family profiles.")
		os.Exit(1)
	}

	appIDs := make([]int, 0, len(games))
	for appID := range games {
		appIDs = append(appIDs, appID)
	}
	sort.Ints(appIDs)

	removed, err := handoff.ExcludeFromCloudMany(appIDs)
	if err != nil {
		ui.Fail(fmt.Sprintf("Owned-game exclusion failed: %v", err))
		os.Exit(1)
	}
	if err := config.SetFamilyOwnedAppIDs(games); err != nil {
		ui.Warn(fmt.Sprintf("Could not cache owned-game list: %v", err))
	}

	ui.Header("CloudRedirect Owned-Game Exclusion")
	if len(accounts) > 0 {
		ui.Row("Public Family Accounts", strconv.Itoa(len(accounts)))
	}
	ui.Row("Owned/Family Apps Cached", strconv.Itoa(len(games)))
	ui.Row("Removed From AdditionalApps", strconv.Itoa(removed))
	ui.Pass("Owned and family-shared AppIDs are excluded from CloudRedirect.")
	if webToken == "" {
		ui.Info("Private family profiles were not enumerated. Re-run with --token to include them.")
	}
	ui.Info("Restart Steam so CloudRedirect rebuilds its namespace.")
	fmt.Println()
}

func parseCloudSyncArgs(args []string) (appIDs []int, accountID string, syncAll bool, wantHelp bool, err error) {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--all":
			syncAll = true
		case arg == "--account" || strings.HasPrefix(arg, "--account="):
			value := ""
			if arg == "--account" {
				if i+1 >= len(args) || strings.HasPrefix(args[i+1], "--") {
					return nil, "", false, false, fmt.Errorf("--account requires an account ID")
				}
				i++
				value = args[i]
			} else {
				value = strings.TrimPrefix(arg, "--account=")
			}
			value = strings.TrimSpace(value)
			if value == "" {
				return nil, "", false, false, fmt.Errorf("--account requires a non-empty account ID")
			}
			accountID = value
		case arg == "--help" || arg == "-h":
			wantHelp = true
		default:
			appID, parseErr := strconv.Atoi(arg)
			if parseErr != nil || appID <= 0 {
				return nil, "", false, false, fmt.Errorf("invalid AppID: %s", arg)
			}
			appIDs = append(appIDs, appID)
		}
	}
	return appIDs, accountID, syncAll, wantHelp, nil
}

func runCloudPruneCommand(args []string) {
	dryRun := false
	force := false
	accountID := ""
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--help" || arg == "-h":
			fmt.Println("Usage: stm cloud prune [--account ID] [--dry-run] [--force]")
			fmt.Println("  Removes remote CloudRedirect app folders that are not in SLSsteam")
			fmt.Println("  AdditionalApps and contain no save payload. Folders whose only file")
			fmt.Println("  is state.cloudredirect are treated as stale metadata.")
			fmt.Println("  --dry-run        Preview without deleting")
			fmt.Println("  --force          Delete unmanaged folders even if they contain save data")
			return
		case arg == "--dry-run" || arg == "-n":
			dryRun = true
		case arg == "--force" || arg == "-f":
			force = true
		case arg == "--account":
			if i+1 >= len(args) || strings.HasPrefix(args[i+1], "--") {
				ui.Fail("--account requires an account ID")
				os.Exit(1)
			}
			i++
			accountID = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--account="):
			accountID = strings.TrimSpace(strings.TrimPrefix(arg, "--account="))
		default:
			ui.Fail(fmt.Sprintf("Unknown prune flag: %s", arg))
			os.Exit(1)
		}
	}
	provider, providerErr := cloud.RemoteProvider()
	if providerErr != nil {
		ui.Fail(providerErr.Error())
		os.Exit(1)
	}
	if accountID == "" {
		_, discovered, scanErr := cloud.ListCloudApps(provider)
		if scanErr != nil {
			ui.Fail(fmt.Sprintf("Could not discover the CloudRedirect account: %v", scanErr))
			ui.Info("Pass --account ID to skip discovery.")
			os.Exit(1)
		}
		accountID = discovered
	}
	if accountID == "" {
		ui.Fail("Could not discover the CloudRedirect account; pass --account ID.")
		os.Exit(1)
	}

	managedIDs, err := handoff.ListUnlockedApps()
	if err != nil {
		ui.Fail(fmt.Sprintf("Could not read SLSsteam AdditionalApps: %v", err))
		os.Exit(1)
	}
	managed := make(map[int]bool, len(managedIDs))
	for _, id := range managedIDs {
		managed[id] = true
	}

	remoteIDs, err := cloud.RemoteAppIDs(accountID)
	if err != nil {
		ui.Fail(fmt.Sprintf("Could not list remote CloudRedirect apps: %v", err))
		os.Exit(1)
	}

	ui.Header("CloudRedirect Remote Prune")
	ui.Row("Managed Apps", strconv.Itoa(len(managed)))
	ui.Row("Remote Apps", strconv.Itoa(len(remoteIDs)))

	pruned := 0
	keptData := 0
	failed := 0
	for _, appID := range remoteIDs {
		if managed[appID] {
			continue
		}
		name := metadata.ResolveAppName(appID)
		if name == "" {
			name = fmt.Sprintf("AppID %d", appID)
		}
		files, fileErr := cloud.RemoteAppFiles(appID, accountID)
		if fileErr != nil {
			ui.Warn(fmt.Sprintf("%s: could not list files: %v", name, fileErr))
			failed++
			continue
		}
		if len(files) > 0 {
			hasPayload := false
			for _, file := range files {
				if filepath.Base(file) != "state.cloudredirect" {
					hasPayload = true
					break
				}
			}
			if hasPayload && !force {
				keptData++
				ui.Info(fmt.Sprintf("Kept %s: still has %d remote file(s); use --force to remove.", name, len(files)))
				continue
			}
		}
		if dryRun {
			ui.Row("Would Remove", name)
			pruned++
			continue
		}
		if provider == "gdrive" {
			if _, folderErr := cloud.DeleteRemoteFolder(appID, accountID); folderErr != nil {
				ui.Warn(fmt.Sprintf("%s: could not remove remote folder: %v", name, folderErr))
				failed++
				continue
			}
		} else if delErr := cloud.DeleteRemoteApp(appID, accountID); delErr != nil {
			ui.Warn(fmt.Sprintf("%s: could not remove files: %v", name, delErr))
			failed++
			continue
		}
		ui.Row("Removed", name)
		pruned++
	}

	ui.Row("Stale Folders", strconv.Itoa(pruned))
	if keptData > 0 {
		ui.Row("Unmanaged With Data", strconv.Itoa(keptData))
	}
	if failed > 0 {
		ui.Row("Failed", strconv.Itoa(failed))
	}
	if dryRun {
		ui.Info("Dry run only; rerun without --dry-run to delete the listed folders.")
	} else if pruned == 0 && failed == 0 {
		ui.Info("No stale remote app folders were found.")
	} else if failed > 0 {
		ui.Warn("Some stale folders could not be removed; rerun 'stm cloud prune'.")
	} else {
		ui.Pass("Stale remote folders removed. CloudRedirect can no longer republish them.")
	}
	ui.Footer()
	fmt.Println()
}

func runCloudSyncCommand(args []string) {
	force := false
	filtered := make([]string, 0, len(args))
	for _, arg := range args {
		if arg == "--force" {
			force = true
			continue
		}
		filtered = append(filtered, arg)
	}
	appIDs, accountID, syncAll, wantHelp, err := parseCloudSyncArgs(filtered)
	if err != nil {
		ui.Fail(err.Error())
		os.Exit(1)
	}
	if wantHelp {
		fmt.Println("Usage: stm cloud sync [AppID...|--all] [--account ID] [--force]")
		fmt.Println("  --all            Sync every managed SLSsteam app with a remote entry")
		fmt.Println("  AppID            Sync only the given AppIDs (repeatable)")
		fmt.Println("  --account ID     Override the discovered CloudRedirect account ID")
		fmt.Println("  --force          Allow an AppID that is not in SLSsteam AdditionalApps")
		return
	}
	if syncAll && len(appIDs) > 0 {
		ui.Fail("Use either --all or explicit AppIDs, not both")
		os.Exit(1)
	}
	if !syncAll && len(appIDs) == 0 {
		ui.Fail("Usage: stm cloud sync [AppID...|--all] [--account ID] [--force]")
		os.Exit(1)
	}

	managed := make(map[int]bool)
	if ids, listErr := handoff.ListUnlockedApps(); listErr == nil {
		for _, id := range ids {
			managed[id] = true
		}
	}
	ui.Header("Cloud Saves Sync")
	var results []*cloud.SyncResult
	if syncAll {
		appIDs, err = handoff.ListUnlockedApps()
	} else if !force {
		for _, appID := range appIDs {
			if !managed[appID] {
				ui.Fail(fmt.Sprintf("AppID %d is not in SLSsteam AdditionalApps; use --force to sync it anyway.", appID))
				ui.Footer()
				fmt.Println()
				os.Exit(1)
			}
		}
	}
	if err == nil {
		for _, appID := range appIDs {
			res, syncErr := cloud.SyncRemoteApp(appID, accountID)
			if syncErr != nil {
				results = append(results, &cloud.SyncResult{
					Success: false,
					AppID:   appID,
					Message: fmt.Sprintf("Error: %v", syncErr),
				})
				continue
			}
			results = append(results, res)
		}
	}
	if err != nil {
		ui.Fail(fmt.Sprintf("Cloud sync failed: %v", err))
		ui.Footer()
		fmt.Println()
		os.Exit(1)
	}

	failed := false
	if len(results) == 0 {
		ui.Info("No cloud saves found to sync.")
	}
	for _, res := range results {
		if res == nil {
			continue
		}
		if res.Success {
			ui.Pass(fmt.Sprintf("%s (%d): %s", res.AppName, res.AppID, res.Message))
		} else {
			failed = true
			ui.Fail(fmt.Sprintf("%s (%d): %s", res.AppName, res.AppID, res.Message))
		}
	}
	ui.Footer()
	fmt.Println()
	if failed {
		os.Exit(1)
	}
}

const cloudPublishRetryDelay = 65 * time.Second

func runCloudPublishCommand(args []string) {
	accountID := ""
	var appIDs []int
	wantHelp := false
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--account":
			if i+1 >= len(args) {
				ui.Fail("--account requires a value")
				os.Exit(1)
			}
			i++
			accountID = strings.TrimSpace(args[i])
			if accountID == "" {
				ui.Fail("--account requires a non-empty value")
				os.Exit(1)
			}
		case "-h", "--help", "help":
			wantHelp = true
		default:
			id, err := strconv.Atoi(strings.TrimSpace(args[i]))
			if err != nil || id <= 0 {
				ui.Fail(fmt.Sprintf("Invalid AppID: %s", args[i]))
				os.Exit(1)
			}
			appIDs = append(appIDs, id)
		}
	}
	if wantHelp || len(appIDs) == 0 {
		fmt.Println("Usage: stm cloud publish <AppID...> [--account ID]")
		fmt.Println("  AppID            Publish local saves for the given AppID (repeatable)")
		fmt.Println("  --account ID     Override the discovered CloudRedirect account ID")
		return
	}

	ui.Header("Cloud Saves Publish")
	failed := false
	for _, appID := range appIDs {
		var result *cloud.PublishResult
		var err error
		for attempt := 1; attempt <= 3; attempt++ {
			result, err = cloud.PublishLocalApp(appID, accountID)
			if err == nil && result != nil && result.Success && result.CNPublished && result.Drained {
				break
			}
			if attempt < 3 {
				ui.Warn(fmt.Sprintf("Publish attempt %d/3 failed for AppID %d; retrying in %s", attempt, appID, cloudPublishRetryDelay))
				time.Sleep(cloudPublishRetryDelay)
			}
		}
		if err != nil {
			failed = true
			ui.Fail(fmt.Sprintf("AppID %d: publish failed: %v", appID, err))
			continue
		}
		if result == nil || !result.Success || !result.CNPublished || !result.Drained {
			failed = true
			message := "publish incomplete"
			if result != nil && result.Message != "" {
				message = result.Message
			}
			ui.Fail(fmt.Sprintf("AppID %d: %s", appID, message))
			continue
		}
		ui.Pass(fmt.Sprintf("%s (%d): local saves published", result.AppName, appID))
	}
	ui.Footer()
	fmt.Println()
	if failed {
		os.Exit(1)
	}
}

func showCloudReady(args ...string) {
	status := cloudready.ApplyOverride(cloudready.Check())
	if len(args) > 0 && (args[0] == "--verbose" || args[0] == "-v") {
		fmt.Printf("%s: %s\n", status.Mode, status.Reason)
		return
	}
	fmt.Println(string(status.Mode))
}

func runCloudScanCommand(args []string) {
	opts, err := parseCloudViewArgs(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if opts.wait || opts.noScan {
		fmt.Fprintln(os.Stderr, "cloud scan does not accept --wait or --no-scan")
		os.Exit(1)
	}
	result, err := scanCloudApps(opts.timeout)
	if err == cloud.ErrScanInProgress {
		return
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "cloud scan failed: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("Cloud scan complete: %d app(s)\n", len(result.Apps))
}

func runCloudStatsCommand(args []string) {
	if len(args) != 1 || (args[0] != "on" && args[0] != "off") {
		ui.Fail("Usage: stm cloud stats <on|off>")
		os.Exit(1)
	}
	enabled := args[0] == "on"
	if err := cloud.SetStatsSync(enabled); err != nil {
		ui.Fail(fmt.Sprintf("Failed to update CloudRedirect stats sync: %v", err))
		os.Exit(1)
	}
	if enabled {
		ui.Pass("CloudRedirect achievement and playtime sync enabled. It may add Steam startup latency.")
		return
	}
	ui.Pass("CloudRedirect achievement and playtime sync disabled. Cloud saves remain active.")
}

func runCloudCommand(args []string) {
	if len(args) == 0 {
		showCloudStatus()
		return
	}

	switch args[0] {
	case "status", "check":
		showCloudStatus(args[1:]...)
	case "list", "ls", "apps":
		showCloudApps(args[1:]...)
	case "sync", "pull":
		runCloudSyncCommand(args[1:])
	case "login", "auth":
		runCloudLoginCommand(args[1:])
	case "logout", "signout":
		runCloudLogoutCommand(args[1:])
	case "exclude", "exclude-app":
		runCloudExcludeCommand(args[1:])
	case "exclude-owned", "owned":
		runCloudExcludeOwnedCommand(args[1:])
	case "prune":
		runCloudPruneCommand(args[1:])
	case "ready":
		showCloudReady(args[1:]...)
	case "scan":
		runCloudScanCommand(args[1:])
	case "publish", "push":
		runCloudPublishCommand(args[1:])
	case "stats":
		runCloudStatsCommand(args[1:])
	case "help", "-h", "--help":
		fmt.Println("Usage: stm cloud <status|list|auth|logout|exclude|exclude-owned|prune|sync|publish|stats|ready> [flags]")
		fmt.Println("  status [--wait|--no-scan]  Show provider, auth state, CLI path and app count")
		fmt.Println("  list [--wait|--no-scan]    List discovered cloud save entries")
		fmt.Println("  auth <provider>            Sign in to gdrive or onedrive through the browser")
		fmt.Println("  logout [provider|--all]    Remove local cloud credentials without touching saves")
		fmt.Println("  exclude <appid>            Keep an owned/family-shared game on normal Steam Cloud")
		fmt.Println("  exclude-owned [--token T]  Remove all owned/family-shared AppIDs automatically")
		fmt.Println("  prune [--dry-run]          Delete stale unmanaged remote app folders")
		fmt.Println("  sync [AppID|--all] [--force]  Sync selected or all managed cloud saves")
		fmt.Println("  publish <AppID...>          Push local saves to the remote provider")
		fmt.Println("  stats <on|off>             Toggle optional achievement/playtime cloud sync")
		fmt.Println("  ready [-v|--verbose]       Print offline hook mode with a reason")
		fmt.Println("  --timeout <duration>       Bound the remote scan (default 60s)")
		fmt.Println("  --account ID               Override discovered CloudRedirect account ID")
	default:
		ui.Fail(fmt.Sprintf("Unknown cloud command: %s", args[0]))
		fmt.Println("Run 'stm cloud help' for usage.")
		os.Exit(1)
	}
}
