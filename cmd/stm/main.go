package main

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/mattn/go-isatty"

	"stm/internal/appstate"
	"stm/internal/assurance"
	"stm/internal/cheevo"
	"stm/internal/cloud"
	"stm/internal/cloudready"
	"stm/internal/completion"
	"stm/internal/config"
	"stm/internal/credits"
	"stm/internal/depotplan"
	"stm/internal/doctor"
	"stm/internal/handoff"
	"stm/internal/install"
	"stm/internal/launchhook"
	"stm/internal/luafile"
	"stm/internal/metadata"
	"stm/internal/planner"
	"stm/internal/postinstall"
	"stm/internal/preflight"
	"stm/internal/purge"
	"stm/internal/report"
	"stm/internal/steam"
	"stm/internal/tui"
	"stm/internal/ui"
	"stm/internal/updater"
	"stm/internal/wrapper"
)

const (
	Version = "3.7.1"
)

var fetchAppDetails = metadata.FetchAppDetails

func printHelp() {
	ui.PrintBanner(Version)
	fmt.Printf(" %sUSAGE%s\n", ui.Bold, ui.Reset)
	fmt.Printf("   %sstm%s %s<command>%s %s[flags]%s\n\n", ui.Cyan, ui.Reset, ui.Mauve, ui.Reset, ui.Subtext, ui.Reset)

	fmt.Printf(" %sCOMMANDS%s\n", ui.Bold, ui.Reset)
	commands := [][2]string{
		{"tui", "Launch interactive terminal companion for AceSLS/SLSsteam"},
		{"search", "Search Steam Store for games and DLCs"},
		{"add", "Unlock game by AppID or .lua file & optionally queue download"},
		{"plan", "Preview depots, DLCs, saves and achievements for an app"},
		{"post", "Refresh managed Steam shortcuts after install"},
		{"remove", "Remove unlocked game from AceSLS/SLSsteam"},
		{"list", "List games currently unlocked in AceSLS/SLSsteam"},
		{"verify", "Verify install, saves and achievements for an app"},
		{"config", "View or set API keys and configuration"},
		{"metadata", "Inspect provider quotas, coverage, and Ryuu requests"},
		{"updates", "List new Hubcap manifests for managed apps"},
		{"manifest", "Generate or repair a single depot manifest"},
		{"cloud", "Manage CloudRedirect saves, stats, and hook readiness"},
		{"doctor", "Check hooks and API pipe; --status shows state, --fix repairs"},
		{"install", "Deploy AceSLS/SLSsteam and CloudRedirect"},
		{"cheevo", "Generate achievement schemas & stats (powered by SLS-AH by niwia)"},
		{"report", "Generate a support bundle; --logs prints the sanitized log tail"},
		{"update", "Check for and install stm binary updates"},
		{"launch", "Launch Steam via managed universal wrapper"},
		{"completion", "Generate shell completion script (bash, zsh, fish)"},
		{"version", "Display version and manifest metadata; --credits shows credits"},
		{"help", "Show this help screen"},
	}

	for _, c := range commands {
		fmt.Printf("   %s%-12s%s %s%s%s\n", ui.Cyan, c[0], ui.Reset, ui.Subtext, c[1], ui.Reset)
	}

	fmt.Printf("\n %sEXAMPLES%s\n", ui.Bold, ui.Reset)
	fmt.Printf("   %s$ stm doctor%s         %s# Inspect current environment health%s\n", ui.Muted, ui.Reset, ui.Subtext, ui.Reset)
	fmt.Printf("   %s$ stm doctor --fix%s   %s# Repair permissions, launchers and config drift%s\n", ui.Muted, ui.Reset, ui.Subtext, ui.Reset)
	fmt.Printf("   %s$ stm install%s        %s# Deploy AceSLS hooks & launchers%s\n", ui.Muted, ui.Reset, ui.Subtext, ui.Reset)
	fmt.Printf("   %s$ stm launch%s         %s# Start Steam with hooks active%s\n\n", ui.Muted, ui.Reset, ui.Subtext, ui.Reset)
}

func printVersion() {
	ui.PrintBanner(Version)
	m, err := config.LoadEmbeddedManifest()
	if err != nil || m == nil {
		ui.Warn("Curated manifest is unavailable; metadata may be incomplete.")
		return
	}

	fmt.Printf("   %sCurated Manifest:%s %s (schema v%s, updated %s)\n\n", ui.Bold, ui.Reset, m.Name, m.SchemaVersion, m.UpdatedAt)
}

func runVersionCommand(args []string) {
	if len(args) > 1 {
		ui.Fail("Usage: stm version [--credits]")
		os.Exit(1)
	}

	printVersion()
	if len(args) == 0 {
		return
	}

	switch args[0] {
	case "--credits":
		credits.PrintCredits()
	case "--help", "-h", "help":
		fmt.Println("Usage: stm version [--credits]")
	default:
		ui.Fail(fmt.Sprintf("Unknown version flag: %s", args[0]))
		os.Exit(1)
	}
}

func showStatus() {
	ui.Header("Steam Tool Manager Status")

	state, err := config.LoadState()
	if err != nil || state.ActiveArch == "" || state.ActiveArch == "unmanaged" {
		ui.Row("Status", "Not Installed (Stock Steam or Unmanaged)")
	} else {
		ui.Row("Architecture", fmt.Sprintf("%s%s%s (installed %s)", ui.Green, state.ActiveArch, ui.Reset, state.InstalledAt))
	}

	snapDir := config.GetSnapshotDir()
	latestSnap := filepath.Join(snapDir, "latest")
	snapshotLabel := "None"
	if fi, err := os.Stat(latestSnap); err == nil && fi.IsDir() {
		target, err := filepath.EvalSymlinks(latestSnap)
		if err != nil {
			snapshotLabel = fmt.Sprintf("%s (unresolved)", filepath.Base(latestSnap))
		} else {
			snapshotLabel = filepath.Base(target)
		}
	}
	ui.Row("Latest Snapshot", snapshotLabel)

	wPath := wrapper.GetWrapperPath()
	if _, err := os.Stat(wPath); err == nil {
		ui.Row("Universal Wrapper", fmt.Sprintf("%sActive%s (%s)", ui.Green, ui.Reset, wPath))
	} else {
		ui.Row("Universal Wrapper", fmt.Sprintf("%sNot Deployed%s", ui.Yellow, ui.Reset))
	}

	if wrapper.IsLocalBinInPath() {
		ui.Row("PATH Precedence", fmt.Sprintf("%sOK%s (~/.local/bin is in $PATH)", ui.Green, ui.Reset))
	} else {
		ui.Row("PATH Precedence", fmt.Sprintf("%sWARNING%s (~/.local/bin missing from $PATH)", ui.Yellow, ui.Reset))
	}

	ui.Footer()
	fmt.Printf("  %sRun 'stm doctor' for detailed diagnostic health checks.%s\n\n", ui.Subtext, ui.Reset)
}

func runSystemRepair() {
	ui.Header("System Repair & Self-Healing")
	ui.Info("Verifying AceSLS hooks, config.yaml flags and the API pipe...")
	if err := install.FixEnvironment(); err != nil {
		ui.Fail(fmt.Sprintf("Error during repair: %v", err))
		os.Exit(1)
	}
	ui.Footer()
	ui.Pass("Environment repaired successfully! Run 'stm doctor' to verify.")
	fmt.Println()
}

func runDoctorCommand(args []string) {
	if len(args) == 0 {
		if issues := doctor.RunDoctor(); issues > 0 {
			os.Exit(1)
		}
		return
	}

	switch args[0] {
	case "--status", "status":
		showStatus()
	case "--fix", "fix":
		if len(args) > 1 {
			runAppRepairCommand(args[1:])
			return
		}
		runSystemRepair()
	case "--help", "-h", "help":
		fmt.Println("Usage: stm doctor [--status | --fix [AppID]]")
		fmt.Println("  --status      Show active architecture, snapshot and launcher state")
		fmt.Println("  --fix [AppID] Repair system drift, or repair one registered app")
	default:
		ui.Fail(fmt.Sprintf("Unknown doctor flag: %s", args[0]))
		fmt.Println("Run 'stm doctor --help' for usage.")
		os.Exit(1)
	}
}

func runPurgeCommand(args []string) {
	for _, arg := range args {
		switch arg {
		case "-h", "--help", "help":
			fmt.Println("Usage: stm purge")
			fmt.Println("  Removes stm-managed Steam hooks, configs, and state, restoring stock Steam.")
			return
		default:
			ui.Fail(fmt.Sprintf("Unknown purge argument: %s", arg))
			os.Exit(1)
		}
	}

	if err := purge.DoPurge(); err != nil {
		ui.Fail(fmt.Sprintf("Purge failed or incomplete: %v", err))
		os.Exit(1)
	}
}

type cloudViewOptions struct {
	wait    bool
	noScan  bool
	timeout time.Duration
}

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
		ui.Warn("CloudRedirect CLI is not installed; run 'stm install' to deploy it.")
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
		ui.Warn("CloudRedirect CLI is not installed; run 'stm install' to deploy it.")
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

func runMetadataCommand(args []string) {
	if len(args) == 0 {
		fmt.Println("Usage: stm metadata <status|contents|audit|explain|request|request-update|request-branch> [args]")
		return
	}
	switch args[0] {
	case "status", "dashboard":
		runMetadataStatusCommand()
	case "contents":
		runMetadataContentsCommand(args[1:])
	case "audit":
		runMetadataAuditCommand()
	case "explain":
		runMetadataExplainCommand(args[1:])
	case "request":
		runMetadataRequestCommand(args[1:], "request")
	case "request-update", "update":
		runMetadataRequestCommand(args[1:], "update")
	case "request-branch", "branch":
		runMetadataRequestCommand(args[1:], "branch")
	case "help", "-h", "--help":
		fmt.Println("Usage: stm metadata <status|contents|audit|explain|request|request-update|request-branch> [args]")
		fmt.Println("  status                         Show provider health, quotas, and key state")
		fmt.Println("  contents <appid>               List depots inside a Hubcap manifest without downloading")
		fmt.Println("  audit                          Compare managed apps with stored Hubcap snapshots")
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
	ui.Info("Run 'stm updates --all' to include unchanged and missing apps.")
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
		fmt.Println("Usage: stm manifest repair <appid> --depot <depotID> [--manifest <gid>]")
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
	case "stats":
		runCloudStatsCommand(args[1:])
	case "help", "-h", "--help":
		fmt.Println("Usage: stm cloud <status|list|auth|logout|exclude|exclude-owned|prune|sync|stats|ready> [flags]")
		fmt.Println("  status [--wait|--no-scan]  Show provider, auth state, CLI path and app count")
		fmt.Println("  list [--wait|--no-scan]    List discovered cloud save entries")
		fmt.Println("  auth <provider>            Sign in to gdrive or onedrive through the browser")
		fmt.Println("  logout [provider|--all]    Remove local cloud credentials without touching saves")
		fmt.Println("  exclude <appid>            Keep an owned/family-shared game on normal Steam Cloud")
		fmt.Println("  exclude-owned [--token T]  Remove all owned/family-shared AppIDs automatically")
		fmt.Println("  prune [--dry-run]          Delete stale unmanaged remote app folders")
		fmt.Println("  sync [AppID|--all] [--force]  Sync selected or all managed cloud saves")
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

func terminateUnhookedSteam(message string) {
	ui.Warn(message)
	steam.KillSteam()
	if steam.IsSteamRunning() {
		ui.Fail("Steam is still running; refusing to relaunch with hooks.")
		os.Exit(1)
	}
}

func startSteamInBackground(wPath string, forwardArgs []string) (*exec.Cmd, error) {
	launchCmd := exec.Command(wPath, forwardArgs...)
	launchCmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}

	devNull, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", os.DevNull, err)
	}
	defer devNull.Close()

	launchCmd.Stdin = devNull
	launchCmd.Stdout = devNull
	launchCmd.Stderr = devNull
	if err := launchCmd.Start(); err != nil {
		return nil, err
	}
	return launchCmd, nil
}

func main() {
	// The pure Go resolver can stall on unreachable IPv6 nameservers during manifest and release downloads.
	net.DefaultResolver.PreferGo = false

	if len(os.Args) < 2 {
		if isatty.IsTerminal(os.Stdout.Fd()) {
			if err := tui.RunTUI(Version); err != nil {
				fmt.Fprintf(os.Stderr, "TUI error: %v\n", err)
				os.Exit(1)
			}
			os.Exit(0)
		}
		printHelp()
		os.Exit(0)
	}

	cmd := os.Args[1]
	args := os.Args[2:]

	switch cmd {
	case "tui", "gui", "app":
		if err := tui.RunTUI(Version); err != nil {
			ui.Fail(fmt.Sprintf("TUI error: %v", err))
			os.Exit(1)
		}

	case "search":
		runSearchCommand(args)

	case "add":
		runAddCommand(args)

	case "plan":
		runPlanCommand(args)

	case "post":
		runPostCommand(args)

	case "remove", "rm":
		runRemoveCommand(args)

	case "list", "ls":
		runListCommand()

	case "verify", "check-app":
		runVerifyCommand(args)

	case "config", "cfg":
		runConfigCommand(args)

	case "cloud":
		runCloudCommand(args)
	case "manifest":
		runManifestCommand(args)
	case "metadata":
		runMetadataCommand(args)
	case "updates":
		runUpdatesCommand(args)

	case "doctor", "doc", "check":
		runDoctorCommand(args)

	case "fix", "repair":
		if len(args) > 0 {
			runAppRepairCommand(args)
		} else {
			runSystemRepair()
		}

	case "install":
		forceArch := ""
		for _, a := range args {
			switch a {
			case "--64", "64", "x86_64":
				forceArch = "x86_64"
			case "--32", "32", "i686":
				ui.Fail("32-bit installs are no longer supported")
				os.Exit(1)
			}
		}
		if err := install.Install(forceArch, Version); err != nil {
			ui.Fail(fmt.Sprintf("Install failed: %v", err))
			os.Exit(1)
		}
		ui.Pass("Steam environment configured and ready!")
		fmt.Printf("     %sYou can now launch Steam via 'stm launch' or from your application menu.%s\n\n", ui.Subtext, ui.Reset)
		credits.PrintCredits()

	case "update", "upgrade":
		if err := updater.RunUpdateCommand(Version); err != nil {
			os.Exit(1)
		}
		if err := install.FixEnvironment(); err != nil {
			ui.Warn(fmt.Sprintf("Post-update repair skipped: %v", err))
		}

	case "status":
		showStatus()

	case "snapshot", "backup":
		ui.Header("Creating Safety Snapshot")
		id, err := install.CreateSnapshot()
		if err != nil {
			ui.Fail(fmt.Sprintf("Failed to create snapshot: %v", err))
			os.Exit(1)
		}
		ui.Footer()
		ui.Pass(fmt.Sprintf("Snapshot created: %s%s%s", ui.Bold, id, ui.Reset))
		fmt.Println()

	case "rollback", "restore":
		ui.Header("Snapshot Rollback")
		ui.Info("Restoring previous hooks, sidecars, and configs...")
		if err := install.Rollback(); err != nil {
			ui.Fail(fmt.Sprintf("Rollback failed: %v", err))
			os.Exit(1)
		}
		ui.Footer()
		ui.Pass("Successfully restored previous working snapshot!")
		fmt.Println()

	case "launch":
		foreground := false
		var forwardArgs []string
		for _, a := range args {
			if a == "--foreground" || a == "-f" || a == "--fg" {
				foreground = true
			} else {
				forwardArgs = append(forwardArgs, a)
			}
		}

		wPath := wrapper.GetWrapperPath()
		if _, err := os.Stat(wPath); os.IsNotExist(err) {
			if err := wrapper.DeployUserLauncher(); err != nil {
				ui.Fail(fmt.Sprintf("Failed to deploy Steam launcher: %v", err))
				os.Exit(1)
			}
		}

		if foreground {
			if steam.IsSteamRunning() && !steam.IsSLSsteamInjectedInRunningSteam() {
				terminateUnhookedSteam("Steam is running UNHOOKED! Terminating and relaunching with hooks...")
			}
			launchCmd := exec.Command(wPath, forwardArgs...)
			launchCmd.Stdin = os.Stdin
			launchCmd.Stdout = os.Stdout
			launchCmd.Stderr = os.Stderr
			if err := launchCmd.Run(); err != nil {
				ui.Fail(fmt.Sprintf("Steam launch failed: %v", err))
				os.Exit(1)
			}
			break
		}

		ui.Header("Steam Universal Launcher")
		if steam.IsSteamRunning() {
			if !steam.IsSLSsteamInjectedInRunningSteam() {
				terminateUnhookedSteam("Steam is running UNHOOKED (AceSLS hooks not attached)!")
				ui.Info("Starting Steam in background with AceSLS hooks...")
				launchCmd, err := startSteamInBackground(wPath, forwardArgs)
				if err != nil {
					ui.Fail(fmt.Sprintf("Failed to relaunch Steam: %v", err))
					os.Exit(1)
				}
				ui.Pass(fmt.Sprintf("Steam relaunched successfully with hooks! (PID: %d)", launchCmd.Process.Pid))
			} else {
				ui.Info("Steam is already running with hooks active. Forwarding launch command to active instance...")
				launchCmd := exec.Command(wPath, forwardArgs...)
				if err := launchCmd.Run(); err != nil {
					ui.Fail(fmt.Sprintf("Failed to forward launch command: %v", err))
					os.Exit(1)
				}
				ui.Pass("Command forwarded successfully!")
			}
		} else {
			ui.Info("Starting Steam in background with AceSLS hooks...")
			launchCmd, err := startSteamInBackground(wPath, forwardArgs)
			if err != nil {
				ui.Fail(fmt.Sprintf("Failed to launch Steam: %v", err))
				os.Exit(1)
			}
			ui.Pass(fmt.Sprintf("Steam launched successfully! (PID: %d)", launchCmd.Process.Pid))
			ui.Info("Tip: Run 'stm launch --foreground' to attach live terminal logs.")
		}
		ui.Footer()

	case "cheevo", "achievements", "achievement":
		runCheevoCommand(args)

	case "report", "troubleshoot", "support":
		runReportCommand(args)

	case "logs", "log":
		runLogsCommand(args)

	case "completion", "autocomplete":
		runCompletionCommand(args)

	case "credits", "credit", "authors", "thanks":
		credits.PrintCredits()

	case "launch-hook", "on-launch":
		launchhook.RunLaunchHook(Version)

	case "purge", "uninstall":
		runPurgeCommand(args)

	case "version", "-v", "--version":
		runVersionCommand(args)

	case "help", "-h", "--help":
		printHelp()

	default:
		ui.Fail(fmt.Sprintf("Unknown command: %s", cmd))
		printHelp()
		os.Exit(1)
	}
}

func runCheevoCommand(args []string) {
	if len(args) > 0 && (args[0] == "set-key" || args[0] == "key") {
		if len(args) < 2 || strings.TrimSpace(args[1]) == "" {
			ui.Fail("Usage: stm cheevo set-key <API_KEY>")
			os.Exit(1)
		}
		key := strings.TrimSpace(args[1])
		if err := config.SetSteamAPIKey(key); err != nil {
			ui.Fail(fmt.Sprintf("Failed to save Steam API key: %v", err))
			os.Exit(1)
		}
		ui.Pass("Steam Web API key saved successfully!")
		fmt.Printf("     %sKey persisted in %s%s\n\n", ui.Subtext, config.GetStateFilePath(), ui.Reset)
		return
	}

	if len(args) > 0 && args[0] == "generate" {
		args = args[1:]
	}

	apiKey := config.GetSteamAPIKey()
	appID := 0
	lang := "english"
	force := false
	generateAll := false

	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case strings.HasPrefix(a, "--key="):
			apiKey = strings.TrimSpace(strings.TrimPrefix(a, "--key="))
		case strings.HasPrefix(a, "--api-key="):
			apiKey = strings.TrimSpace(strings.TrimPrefix(a, "--api-key="))
		case a == "--key" || a == "--api-key":
			if i+1 >= len(args) || strings.TrimSpace(args[i+1]) == "" || strings.HasPrefix(args[i+1], "--") {
				ui.Fail(a + " requires an API key")
				os.Exit(1)
			}
			i++
			apiKey = strings.TrimSpace(args[i])
		case strings.HasPrefix(a, "--lang="):
			lang = strings.TrimSpace(strings.TrimPrefix(a, "--lang="))
			if lang == "" {
				ui.Fail("--lang requires a language code")
				os.Exit(1)
			}
		case a == "--lang":
			if i+1 >= len(args) || strings.TrimSpace(args[i+1]) == "" || strings.HasPrefix(args[i+1], "--") {
				ui.Fail("--lang requires a language code")
				os.Exit(1)
			}
			i++
			lang = strings.TrimSpace(args[i])
		case a == "--all":
			generateAll = true
		case a == "--force" || a == "-f":
			force = true
		case strings.HasPrefix(a, "-"):
			ui.Fail(fmt.Sprintf("Unknown cheevo flag: %s", a))
			os.Exit(1)
		default:
			id, err := strconv.Atoi(a)
			if err != nil || id <= 0 {
				ui.Fail(fmt.Sprintf("Invalid AppID: %s", a))
				os.Exit(1)
			}
			appID = id
		}
	}

	if generateAll && appID > 0 {
		ui.Fail("Use either an AppID or --all, not both")
		os.Exit(1)
	}

	if apiKey == "" {
		ui.Header("Steam Achievement Schema Generator")
		ui.Info("SLSsteam can fetch achievement schemas at game launch when MaxSchemaTries is greater than 0. A Web API key is only needed to pre-seed offline cache files.")
		ui.Warn("Pre-seeding local schemas requires a free Steam Web API key.")
		fmt.Printf("        %s→ Get your free key at:%s %shttps://steamcommunity.com/dev/apikey%s\n", ui.Subtext, ui.Reset, ui.Sky, ui.Reset)
		fmt.Printf("        %s→ Save it using:%s %sstm cheevo set-key <YOUR_API_KEY>%s\n", ui.Subtext, ui.Reset, ui.Bold, ui.Reset)
		fmt.Printf("        %s→ Or run with:%s   %sstm cheevo --api-key=<KEY>%s\n\n", ui.Subtext, ui.Reset, ui.Bold, ui.Reset)
		os.Exit(1)
	}

	sdir, err := steam.FindSteamDir()
	if err != nil || sdir == "" {
		ui.Fail("Could not locate Steam installation directory!")
		os.Exit(1)
	}

	if appID > 0 {
		ui.Header(fmt.Sprintf("Generating Achievement Schema (AppID %d)", appID))
		ui.Info("Using SLS-AH schema generation algorithms (credit: niwia/SLSah)")
		res, err := cheevo.GenerateForApp(nil, sdir, apiKey, appID, lang, force)
		if err != nil {
			ui.Fail(fmt.Sprintf("Achievement generation failed: %s", config.RedactSecrets(err.Error())))
			os.Exit(1)
		}
		ui.Footer()
		if res.Skipped {
			ui.Pass(fmt.Sprintf("AppID %d schema is already up-to-date (use --force to overwrite)", appID))
		} else {
			ui.Pass(fmt.Sprintf("Generated %d achievement(s) for %s (%d)", res.AchievementCount, res.GameName, appID))
			fmt.Printf("     %sSchema written to appcache/stats/UserGameStatsSchema_%d.bin%s\n", ui.Subtext, appID, ui.Reset)
			if res.StatsWrittenCount > 0 {
				fmt.Printf("     %sCreated %d user stat tracking file(s)%s\n", ui.Subtext, res.StatsWrittenCount, ui.Reset)
			}
		}
		fmt.Println()
	} else {
		ui.Header("Batch Generating Achievement Schemas")
		ui.Info("Using SLS-AH schema generation algorithms (credit: niwia/SLSah)")
		ui.Info("Scanning libraryfolders.vdf for installed games...")
		results, err := cheevo.GenerateForAllInstalled(nil, sdir, apiKey, lang, force)
		if err != nil {
			ui.Fail(fmt.Sprintf("Batch generation failed: %s", config.RedactSecrets(err.Error())))
			os.Exit(1)
		}
		ui.Footer()
		generatedCount := 0
		skippedCount := 0
		for _, res := range results {
			if res.Skipped {
				skippedCount++
				fmt.Printf("  ●  AppID %d: already up-to-date\n", res.AppID)
			} else {
				generatedCount++
				fmt.Printf("  ✔  %s (%d): %d achievements generated\n", res.GameName, res.AppID, res.AchievementCount)
			}
		}
		fmt.Println()
		ui.Pass(fmt.Sprintf("Processed %d game(s): %d generated, %d up-to-date", len(results), generatedCount, skippedCount))
		fmt.Printf("     %sRestart Steam ('stm launch') to reload achievement caches.%s\n\n", ui.Subtext, ui.Reset)
	}
}

func parsePositiveInt(value string) (int, bool) {
	n, err := strconv.Atoi(strings.TrimSpace(value))
	return n, err == nil && n > 0
}

func runReportCommand(args []string) {
	outPath := "stm-report.txt"
	copyToClip := false
	showLogs := false
	logsLines := 50

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--logs":
			showLogs = true
			if i+1 < len(args) {
				if lines, ok := parsePositiveInt(args[i+1]); ok {
					logsLines = lines
					i++
				}
			}
		case strings.HasPrefix(arg, "--logs="):
			lines, ok := parsePositiveInt(strings.TrimPrefix(arg, "--logs="))
			if !ok {
				ui.Fail("--logs requires a positive line count")
				os.Exit(1)
			}
			showLogs = true
			logsLines = lines
		case arg == "--copy" || arg == "-c":
			copyToClip = true
		case arg == "--output" || arg == "-o":
			if i+1 >= len(args) || strings.TrimSpace(args[i+1]) == "" {
				ui.Fail(arg + " requires an output path")
				os.Exit(1)
			}
			i++
			outPath = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--output="):
			outPath = strings.TrimSpace(strings.TrimPrefix(arg, "--output="))
			if outPath == "" {
				ui.Fail("--output requires an output path")
				os.Exit(1)
			}
		default:
			ui.Fail(fmt.Sprintf("Unknown report flag: %s", arg))
			os.Exit(1)
		}
	}

	if showLogs {
		report.PrintRecentLogs(logsLines)
		return
	}

	ui.Header("Generating Troubleshooting Support Bundle")
	ui.Info("Gathering system info, AceSLS hooks, pipe status, and sanitized logs...")

	rep := report.GenerateReport(Version)

	if err := report.SaveReport(rep, outPath); err != nil {
		ui.Fail(fmt.Sprintf("Failed to save report: %v", err))
		os.Exit(1)
	}

	absPath, _ := filepath.Abs(outPath)
	ui.Pass(fmt.Sprintf("Report saved successfully to: %s%s%s", ui.Bold, absPath, ui.Reset))

	if copyToClip {
		if err := report.CopyToClipboard(rep); err != nil {
			ui.Warn(fmt.Sprintf("Clipboard copy skipped: %v", err))
		} else {
			ui.Pass("Diagnostic report copied to clipboard! (Ready to paste on GitHub or Discord)")
		}
	} else {
		fmt.Printf("     %sTip: Run 'stm report --copy' to automatically copy to clipboard.%s\n", ui.Subtext, ui.Reset)
	}
	ui.Footer()
}

func runLogsCommand(args []string) {
	if len(args) > 1 {
		ui.Fail("Usage: stm report --logs [line count]")
		os.Exit(1)
	}

	lines := 50
	if len(args) == 1 {
		val, err := strconv.Atoi(args[0])
		if err != nil || val <= 0 {
			ui.Fail(fmt.Sprintf("Invalid line count: %s", args[0]))
			os.Exit(1)
		}
		lines = val
	}
	report.PrintRecentLogs(lines)
}

func runCompletionCommand(args []string) {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		ui.Header("Shell Autocompletion Scripts")
		fmt.Printf("   %sUsage:%s stm completion <bash|zsh|fish>\n\n", ui.Bold, ui.Reset)
		fmt.Printf("   %sBash:%s\n", ui.Cyan, ui.Reset)
		fmt.Printf("     eval \"$(stm completion bash)\"   # Temporary for current session\n")
		fmt.Printf("     stm completion bash > \"${XDG_DATA_HOME:-$HOME/.local/share}/bash-completion/completions/stm\"\n\n")
		fmt.Printf("   %sZsh:%s\n", ui.Cyan, ui.Reset)
		fmt.Printf("     stm completion zsh > ~/.zfunc/_stm\n\n")
		fmt.Printf("   %sFish:%s\n", ui.Cyan, ui.Reset)
		fmt.Printf("     stm completion fish > \"${XDG_CONFIG_HOME:-$HOME/.config}/fish/completions/stm.fish\"\n\n")
		ui.Footer()
		return
	}

	shell := strings.ToLower(args[0])
	switch shell {
	case "bash":
		fmt.Print(completion.GenBashCompletion())
	case "zsh":
		fmt.Print(completion.GenZshCompletion())
	case "fish":
		fmt.Print(completion.GenFishCompletion())
	default:
		ui.Fail(fmt.Sprintf("Unsupported shell: %s. Supported: bash, zsh, fish", shell))
		os.Exit(1)
	}
}

func runSearchCommand(args []string) {
	if len(args) == 0 {
		ui.Fail("Usage: stm search [--source steam|hubcap] <game title>")
		os.Exit(1)
	}
	source := "steam"
	words := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		if args[i] == "--source" && i+1 < len(args) {
			i++
			source = strings.ToLower(strings.TrimSpace(args[i]))
			continue
		}
		words = append(words, args[i])
	}
	query := strings.Join(words, " ")
	if source == "hubcap" {
		runHubcapSearch(query)
		return
	}
	ui.Info(fmt.Sprintf("Searching Steam Store for %q...", query))
	results, err := metadata.SearchStore(query)
	if err != nil {
		ui.Fail(fmt.Sprintf("Search failed: %v", err))
		os.Exit(1)
	}
	if len(results) == 0 {
		ui.Warn("No matching games found.")
		return
	}
	ui.Header(fmt.Sprintf("Search Results (%d matches)", len(results)))
	for _, item := range results {
		price := item.Price
		if price == "" {
			price = "Free / Unpriced"
		}
		ui.Row(fmt.Sprintf("AppID %-8d", item.AppID), fmt.Sprintf("%-45s [%s]", item.Name, price))
	}
	ui.Footer()
	fmt.Printf("  %sTo add a game: stm add <appid> [--install] [--provider hubcap|luatools|ryuu]%s\n\n", ui.Subtext, ui.Reset)
	fmt.Printf("  %sLibrary-only:  stm add <appid> --library-only%s\n\n", ui.Subtext, ui.Reset)
}

func runHubcapSearch(query string) {
	if config.GetHubcapKey() == "" {
		ui.Fail("Hubcap API key is not configured")
		os.Exit(1)
	}
	ui.Info(fmt.Sprintf("Searching Hubcap library for %q...", query))
	results, err := metadata.SearchHubcapLibrary(query, 50)
	if err != nil {
		ui.Fail(fmt.Sprintf("Hubcap search failed: %v", err))
		os.Exit(1)
	}
	ui.Header(fmt.Sprintf("Hubcap Search Results (%d matches)", len(results)))
	for _, item := range results {
		manifest := "no"
		if item.ManifestAvailable {
			manifest = "yes"
		}
		ui.Row(fmt.Sprintf("AppID %-8s", item.GameID), fmt.Sprintf("%-45s manifest %s  %s", item.GameName, manifest, item.ManifestUpdated))
	}
	ui.Footer()
	fmt.Println()
}

func parseAppIDArg(args []string) (int, bool) {
	if len(args) == 0 {
		return 0, false
	}
	appID, err := strconv.Atoi(args[0])
	if err != nil || appID <= 0 {
		return 0, false
	}
	return appID, true
}

func configuredDLCs(appID int) map[int]string {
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

func fallbackDLCs(appID int, preferred map[int]string) ([]int, map[int]string) {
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
	configured := configuredDLCs(appID)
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

func lookupAppMetadata(appID int) (string, []int, map[int]string) {
	name := ""
	dlcIDs := []int{}
	dlcNames := make(map[int]string)
	seen := make(map[int]bool)
	if info, err := fetchAppDetails(appID); err == nil && info != nil {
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
		dlcIDs, dlcNames = fallbackDLCs(appID, dlcNames)
	} else {
		configured := configuredDLCs(appID)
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
	return name, dlcIDs, dlcNames
}

func installStateFromStatus(status *handoff.NativeInstallStatus, err error) (appstate.DownloadState, bool) {
	state := appstate.DownloadState{
		State:       "unknown",
		LastChecked: time.Now().Format(time.RFC3339),
	}
	if status == nil {
		if err != nil {
			state.State = "failed"
			state.Detail = err.Error()
		}
		return state, false
	}
	state.BytesToDownload = status.BytesToDownload
	state.SizeOnDisk = status.SizeOnDisk
	state.Detail = status.Detail
	switch {
	case status.Complete:
		state.State = "installed"
	case status.Started:
		state.State = "downloading"
	default:
		state.State = "queued"
	}
	if err != nil {
		state.State = "failed"
		state.Detail = err.Error()
	}
	return state, status.Complete && err == nil
}

func recordFromChecks(appID int, name string, installState appstate.DownloadState, installed bool, saves assurance.SaveStatus, achievements assurance.AchievementStatus) appstate.Record {
	return appstate.Record{
		AppID:     appID,
		Name:      name,
		Installed: installed,
		Download:  installState,
		Saves: appstate.SaveState{
			Ready:       saves.Ready,
			Provider:    saves.Provider,
			AccountID:   saves.AccountID,
			Issues:      saves.Issues,
			Warnings:    saves.Warnings,
			LastChecked: time.Now().Format(time.RFC3339),
		},
		Achievements: appstate.AchievementState{
			Ready:         achievements.Ready,
			CheckedAppIDs: achievements.CheckedAppIDs,
			SchemaPresent: achievements.SchemaPresent,
			Skipped:       achievements.Skipped,
			Issues:        achievements.Issues,
			LastChecked:   time.Now().Format(time.RFC3339),
		},
	}
}

func runVerifyCommand(args []string) {
	appID, ok := parseAppIDArg(args)
	if !ok {
		ui.Fail("Usage: stm verify <appid>")
		os.Exit(1)
	}

	ui.Header(fmt.Sprintf("Verify App %d", appID))
	name, dlcIDs, _ := lookupAppMetadata(appID)
	fmt.Printf("  %sGame:%s %s\n", ui.Bold, ui.Reset, name)

	installStatus, installErr := handoff.InstallStatus(appID)
	installState, installed := installStateFromStatus(installStatus, installErr)
	saves := assurance.CheckSaves()
	achievements := assurance.CheckAchievements(appID, dlcIDs)

	if installed {
		ui.Pass(fmt.Sprintf("Install: installed (%s)", formatBytes(installState.SizeOnDisk)))
	} else {
		ui.Warn(fmt.Sprintf("Install: %s (%s)", installState.State, installState.Detail))
	}
	if saves.Ready {
		ui.Pass(fmt.Sprintf("Saves: CloudRedirect ready (%s)", saves.AccountID))
	} else {
		ui.Fail("Saves: not ready")
		for _, issue := range saves.Issues {
			ui.Warn(fmt.Sprintf("   - %s", issue))
		}
	}
	if achievements.Ready {
		ui.Pass(fmt.Sprintf("Achievements: %d app schema(s) ready", len(achievements.SchemaPresent)))
	} else {
		ui.Fail("Achievements: not ready")
		for _, issue := range achievements.Issues {
			ui.Warn(fmt.Sprintf("   - %s", issue))
		}
	}

	record := recordFromChecks(appID, name, installState, installed, saves, achievements)
	if err := appstate.Upsert(record); err != nil {
		ui.Warn(fmt.Sprintf("Could not persist verification state: %v", err))
	}
	ui.Footer()
	if !installed || !saves.Ready || !achievements.Ready {
		os.Exit(1)
	}
	ui.Pass("All release gates passed for this app.")
	fmt.Println()
}

func runAppRepairCommand(args []string) {
	appID, ok := parseAppIDArg(args)
	if !ok {
		ui.Fail("Usage: stm doctor --fix <appid>")
		os.Exit(1)
	}

	ui.Header(fmt.Sprintf("Repair App %d", appID))
	name, dlcIDs, dlcNames := lookupAppMetadata(appID)
	if err := install.EnsureCloudRedirectConfig(); err != nil {
		ui.Warn(fmt.Sprintf("CloudRedirect config repair failed: %v", err))
	} else {
		ui.Pass("CloudRedirect sync settings enabled.")
	}

	res, err := handoff.PerformHandoff(handoff.HandoffOptions{
		AppID:                appID,
		AppName:              name,
		DLCAppIDs:            dlcIDs,
		DLCDetails:           dlcNames,
		IgnoreMetadataBudget: handoff.IgnoreMetadataBudgetFromEnv(),
	})
	if err != nil {
		ui.Fail(fmt.Sprintf("App repair failed: %v", err))
		os.Exit(1)
	}
	fmt.Printf("  %sKeys/MRCs:%s %d/%d, manifests seeded %d, plugins %d\n", ui.Bold, ui.Reset, res.KeysAdded, res.MRCsResolved, res.ManifestsSeeded, res.PluginsDeployed)
	sources := res.DLCSources
	fmt.Printf("  %sDLCs:%s %d (store=%d lua=%d state=%d config=%d), plugins updated %d\n",
		ui.Bold, ui.Reset, sources["final"], sources["store"], sources["lua"], sources["state"], sources["config"], res.PluginsChanged)

	installStatus, installErr := handoff.InstallStatus(appID)
	installState, installed := installStateFromStatus(installStatus, installErr)
	saves := assurance.CheckSaves()
	achievements := assurance.CheckAchievementsWithSkips(appID, res.DLCAppIDs, res.AchievementSkips)
	record := recordFromChecks(appID, name, installState, installed, saves, achievements)
	if err := appstate.Upsert(record); err != nil {
		ui.Warn(fmt.Sprintf("Could not persist repair state: %v", err))
	}

	for _, issue := range res.AssuranceIssues {
		ui.Warn(fmt.Sprintf("   - %s", issue))
	}
	for _, issue := range saves.Issues {
		ui.Warn(fmt.Sprintf("   - %s", issue))
	}
	for _, issue := range achievements.Issues {
		ui.Warn(fmt.Sprintf("   - %s", issue))
	}
	ui.Footer()
	if len(res.AssuranceIssues) > 0 || !saves.Ready || !achievements.Ready {
		ui.Fail("App repair could not satisfy all release gates.")
		os.Exit(1)
	}
	ui.Pass("App repaired; saves and achievements are ready.")
	fmt.Println()
}

func truncateText(value string, max int) string {
	if max <= 0 || len(value) <= max {
		return value
	}
	return value[:max-1] + "…"
}

func warnLargeBaseDepots(appID int, catalog []metadata.AppDepot, selected map[int]bool) {
	preferNative := metadata.HasNativeBase(catalog, runtime.GOOS)
	large := make([]metadata.AppDepot, 0, 2)
	for _, depot := range catalog {
		if depot.Role != "base" || depot.Blacklisted || !depot.RunsOn(runtime.GOOS) {
			continue
		}
		if preferNative && len(depot.OSList) > 0 && !depot.NativeOn(runtime.GOOS) {
			continue
		}
		if selected != nil && !selected[depot.ID] {
			continue
		}
		if depot.Size > 10*1024*1024*1024 {
			large = append(large, depot)
		}
	}
	if len(large) < 2 {
		return
	}
	sort.Slice(large, func(i, j int) bool { return large[i].Size > large[j].Size })
	ui.Warn(fmt.Sprintf("Multiple large base depots detected for AppID %d:", appID))
	for _, depot := range large {
		fmt.Printf("     %s- depot %d: %s%s\n", ui.Subtext, depot.ID, formatBytes(depot.Size), ui.Reset)
	}
	ui.Info("The CLI applies every detected variant. Use 'stm tui', open the game, press [D], select one base depot, then install from there.")
}

func formatBytes(value int64) string {
	if value <= 0 {
		return "0 B"
	}
	const unit = 1024
	units := []string{"B", "KB", "MB", "GB", "TB"}
	size := float64(value)
	index := 0
	for size >= unit && index < len(units)-1 {
		size /= unit
		index++
	}
	return fmt.Sprintf("%.1f %s", size, units[index])
}

func yesNo(value bool) string {
	if value {
		return fmt.Sprintf("%syes%s", ui.Green, ui.Reset)
	}
	return fmt.Sprintf("%sno%s", ui.Yellow, ui.Reset)
}

func planLanguageArg(args []string) string {
	for i, arg := range args {
		if strings.HasPrefix(arg, "--language=") {
			if value := strings.TrimSpace(strings.TrimPrefix(arg, "--language=")); value != "" {
				return value
			}
		}
		if arg == "--language" && i+1 < len(args) {
			if value := strings.TrimSpace(args[i+1]); value != "" {
				return value
			}
		}
	}
	return "english"
}

func runPlanCommand(args []string) {
	appID, ok := parseAppIDArg(args)
	if !ok {
		ui.Fail("Usage: stm plan <appid> [--language <lang>]")
		os.Exit(1)
	}

	ui.Header(fmt.Sprintf("Install Plan for App %d", appID))
	name, dlcIDs, _ := lookupAppMetadata(appID)
	appType := "app"
	if info, err := metadata.FetchAppDetails(appID); err == nil && info != nil {
		if info.Name != "" {
			name = info.Name
		}
		if info.Type != "" {
			appType = info.Type
		}
	}
	plan := planner.Build(planner.Collect(appID, name, appType, dlcIDs, planLanguageArg(args)))

	fmt.Printf("  %sGame:%s %s\n", ui.Bold, ui.Reset, plan.Name)
	ui.Row("Type", plan.Type)
	ui.Row("DLC AppIDs", fmt.Sprintf("%d", len(plan.DLCIDs)))
	ui.Row("Language", fmt.Sprintf("%s (Steam client setting)", plan.Language))
	ui.Row("Metadata priority", config.GetMetadataPriority())
	if state, err := config.LoadState(); err == nil && state.LastMetadataFallback != "" {
		ui.Row("Last metadata fallback", state.LastMetadataFallback)
	}
	planKeys := make(map[int]string)
	planManifests := make(map[int]string)
	for _, depot := range plan.Depots {
		id, err := strconv.Atoi(depot.DepotID)
		if err != nil || id <= 0 {
			continue
		}
		if depot.KeyReady {
			planKeys[id] = "available"
		}
		if depot.ManifestReady {
			planManifests[id] = "available"
		}
	}
	renderPreflightReport(preflight.Evaluate(preflight.Options{AppID: appID, DepotKeys: planKeys, ManifestIDs: planManifests}))
	ui.Row("Registered in AceSLS", yesNo(plan.Registered))
	ui.Row("CloudRedirect saves", yesNo(plan.SavesReady))
	ui.Row("Achievement schemas", yesNo(plan.AchievementsReady))
	ui.Row("Install state", fmt.Sprintf("%s%s%s", ui.Bold, plan.InstallState, ui.Reset))
	if plan.InstallDetail != "" {
		ui.Row("Install detail", plan.InstallDetail)
	}

	if len(plan.Depots) > 0 {
		fmt.Printf("\n  %sDepot readiness:%s\n", ui.Bold, ui.Reset)
		for _, depot := range plan.Depots {
			detail := fmt.Sprintf("key %s, manifest %s", yesNo(depot.KeyReady), yesNo(depot.ManifestReady))
			if depot.KeySource != "" && depot.KeySource != "config" {
				detail += fmt.Sprintf("; key from %s", depot.KeySource)
			}
			if depot.ManifestSource != "" && depot.ManifestSource != "config" {
				detail += fmt.Sprintf("; manifest from %s", depot.ManifestSource)
			}
			if depot.Selected {
				detail += "; selected"
			}
			ui.Row(fmt.Sprintf("  depot %s", depot.DepotID), detail)
		}
	}
	if len(plan.Actions) > 0 {
		fmt.Printf("\n  %sRecommended actions:%s\n", ui.Bold, ui.Reset)
		for _, action := range plan.Actions {
			fmt.Printf("    %s→ %s%s\n", ui.Subtext, ui.Reset, action)
		}
	}
	for _, warning := range plan.Warnings {
		ui.Warn(warning)
	}
	ui.Footer()
	fmt.Println()
}

func runPostCommand(args []string) {
	appID, ok := parseAppIDArg(args)
	if !ok {
		ui.Fail("Usage: stm post <appid> [--shortcuts]")
		os.Exit(1)
	}

	for _, flag := range args[1:] {
		if flag != "--shortcuts" {
			ui.Fail(fmt.Sprintf("Unknown post-install flag: %s", flag))
			os.Exit(1)
		}
	}

	ui.Header(fmt.Sprintf("Post-Install Tasks for App %d", appID))
	result, err := postinstall.Run(postinstall.Options{
		AppID:            appID,
		RefreshShortcuts: true,
	})
	if result != nil {
		for _, task := range result.Tasks {
			ui.Pass(task)
		}
	}
	if err != nil {
		ui.Fail(err.Error())
		ui.Footer()
		fmt.Println()
		os.Exit(1)
	}
	ui.Footer()
	ui.Pass("Post-install tasks completed.")
	fmt.Println()
}

type preparedAdd struct {
	appID    int
	appName  string
	dlcs     []int
	dlcNames map[int]string
	opts     handoff.HandoffOptions
	note     string
}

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
		ui.Fail("Usage: stm add <appid|file.lua|bundle.zip> [--install] [--post] [--lock] [--provider hubcap|luatools|ryuu] [--no-provider-preflight] [--hubcap-lua|--hubcap-lua-base] [--branch <name>] [--library-only] [--allow-incomplete] [--strict]")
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
			ui.Info("Check 'stm verify <appid>' or Steam's downloads list before treating this as installed.")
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
		fmt.Printf("     %sFix the issues above, then re-run 'stm add %d --install'.%s\n", ui.Subtext, appID, ui.Reset)
		fmt.Println()
		os.Exit(2)
	}
	if installFailed {
		os.Exit(3)
	}

	postFailed := false
	if postInstall && !autoInstall {
		ui.Info("Post-install tasks skipped; use 'stm post <appid>' after installing.")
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
		ui.Info("Download still running; run 'stm post <appid>' once Steam finishes.")
	}
	if postFailed {
		os.Exit(4)
	}
	fmt.Println()
}

func runRemoveCommand(args []string) {
	if len(args) == 0 {
		ui.Fail("Usage: stm remove <appid>")
		os.Exit(1)
	}
	appID, err := strconv.Atoi(args[0])
	if err != nil || appID <= 0 {
		ui.Fail(fmt.Sprintf("Invalid AppID: %s", args[0]))
		os.Exit(1)
	}
	if err := handoff.RemoveApp(appID); err != nil {
		ui.Fail(fmt.Sprintf("Failed to remove app: %v", err))
		os.Exit(1)
	}
	if store, err := appstate.Load(); err == nil {
		store.Delete(appID)
		_ = store.Save()
	}
	if err := appstate.ForgetUnlocked(appID); err != nil {
		ui.Warn(fmt.Sprintf("Could not update unlocked apps list: %v", err))
	}
	ui.Pass(fmt.Sprintf("Removed AppID %d from AceSLS/SLSsteam configuration.", appID))
}

func runListCommand() {
	apps, err := appstate.UnlockedApps()
	if err != nil {
		ui.Fail(fmt.Sprintf("Failed to list apps: %v", err))
		os.Exit(1)
	}
	ui.Header(fmt.Sprintf("Games unlocked by STM/SLSsteam (%d total)", len(apps)))
	if len(apps) == 0 {
		fmt.Printf("  %sNo games registered yet. Run 'stm search <game>' or 'stm add <appid>'.%s\n", ui.Subtext, ui.Reset)
	} else {
		for _, id := range apps {
			ui.Row(fmt.Sprintf("AppID %-8d", id), "Unlocked in AceSLS/SLSsteam")
		}
	}
	ui.Footer()
	fmt.Println()
}

func maskSecret(s string) string {
	if s == "" {
		return fmt.Sprintf("%s(not configured)%s", ui.Subtext, ui.Reset)
	}
	if len(s) <= 8 {
		return "********"
	}
	return s[:4] + "..." + s[len(s)-4:]
}

func runConfigCommand(args []string) {
	if len(args) == 0 || args[0] == "get" || args[0] == "list" || args[0] == "show" {
		ui.Header("STM Configuration & Integration Keys")
		ui.Row("Hubcap API Key", maskSecret(config.GetHubcapKey()))
		ui.Row("Ryuu Auth Key", maskSecret(config.GetRyuuKey()))
		luatoolsToken, _, _ := config.GetLuaToolsSession()
		if luatoolsToken == "" && metadata.LuaToolsSessionAvailable() {
			luatoolsToken = "available via Lumen session"
		}
		ui.Row("lua.tools Session", maskSecret(luatoolsToken))
		ui.Row("Metadata Priority", config.GetMetadataPriority())
		ui.Row("Hubcap Budget Mode", config.GetHubcapBudgetMode())
		providers := make([]string, 0, 3)
		if config.GetHubcapKey() != "" {
			providers = append(providers, "Hubcap")
		}
		if metadata.LuaToolsSessionAvailable() {
			providers = append(providers, "lua.tools")
		}
		if config.GetRyuuKey() != "" {
			providers = append(providers, "Ryuu")
		}
		if len(providers) == 0 {
			ui.Row("Metadata Providers", fmt.Sprintf("%snone configured%s", ui.Yellow, ui.Reset))
		} else {
			ui.Row("Metadata Providers", strings.Join(providers, " + "))
		}
		if state, err := config.LoadState(); err == nil && state.LastMetadataFallback != "" {
			ui.Row("Last Fallback", state.LastMetadataFallback)
		}

		if ks, err := metadata.LoadKeyStore(); err == nil {
			ui.Row("Cached Depot Keys", fmt.Sprintf("%d keys in local keystore", len(ks.DepotKeys)))
		}

		ui.Footer()
		fmt.Printf("  %sTo configure keys:%s\n", ui.Bold, ui.Reset)
		fmt.Printf("    stm config set hubcap_key <KEY>         %s# Set Hubcap manifest API key%s\n", ui.Subtext, ui.Reset)
		fmt.Printf("    stm config set ryuu_key <KEY>           %s# Set Ryuu Manifests auth key%s\n", ui.Subtext, ui.Reset)
		fmt.Printf("    stm cheevo set-key <KEY>                %s# Optional offline achievement pre-seed%s\n", ui.Subtext, ui.Reset)
		fmt.Printf("    stm config set luatools_token <TOKEN>   %s# Set lua.tools access token%s\n", ui.Subtext, ui.Reset)
		fmt.Printf("    stm config set metadata_priority <p>    %s# Prefer hubcap, luatools, or ryuu first%s\n", ui.Subtext, ui.Reset)
		fmt.Printf("    stm config set hubcap_budget_mode <m>   %s# local, hybrid, or server%s\n\n", ui.Subtext, ui.Reset)
		return
	}

	subcmd := strings.ToLower(args[0])
	switch subcmd {
	case "set":
		if len(args) < 3 {
			ui.Fail("Usage: stm config set <key_name> <value>")
			ui.Info("Supported keys: hubcap_key, ryuu_key, steam_api_key, luatools_token, metadata_priority, hubcap_budget_mode")
			os.Exit(1)
		}
		keyName := strings.ToLower(args[1])
		val := strings.TrimSpace(args[2])

		switch keyName {
		case "hubcap", "hubcap_key", "hubcap_api_key":
			if err := config.SetHubcapKey(val); err != nil {
				ui.Fail(fmt.Sprintf("Failed to set Hubcap key: %v", err))
				os.Exit(1)
			}
			ui.Pass("✓ Hubcap API Key saved successfully.")
		case "ryuu", "ryuu_key", "ryuu_auth_key":
			if err := config.SetRyuuKey(val); err != nil {
				ui.Fail(fmt.Sprintf("Failed to set Ryuu auth key: %v", err))
				os.Exit(1)
			}
			ui.Pass("✓ Ryuu Auth Key saved successfully.")
		case "steam_api_key", "steam_key", "steam":
			if err := config.SetSteamAPIKey(val); err != nil {
				ui.Fail(fmt.Sprintf("Failed to set Steam API key: %v", err))
				os.Exit(1)
			}
			ui.Pass("✓ Steam Web API Key saved successfully.")
		case "luatools", "luatools_token", "lua_tools_token":
			if err := config.SetLuaToolsSession(val, "", 0); err != nil {
				ui.Fail(fmt.Sprintf("Failed to set lua.tools token: %v", err))
				os.Exit(1)
			}
			ui.Pass("✓ lua.tools Access Token saved successfully.")
		case "metadata_priority", "metadata", "priority":
			if err := config.SetMetadataPriority(val); err != nil {
				ui.Fail(err.Error())
				os.Exit(1)
			}
			ui.Pass(fmt.Sprintf("✓ Metadata priority set to %s.", config.GetMetadataPriority()))
		case "hubcap_budget_mode", "hubcap_budget", "budget_mode":
			if err := config.SetHubcapBudgetMode(val); err != nil {
				ui.Fail(err.Error())
				os.Exit(1)
			}
			ui.Pass(fmt.Sprintf("✓ Hubcap budget mode set to %s.", config.GetHubcapBudgetMode()))
		default:
			ui.Fail(fmt.Sprintf("Unknown configuration key: %s", keyName))
			ui.Info("Supported keys: hubcap_key, ryuu_key, steam_api_key, luatools_token, metadata_priority, hubcap_budget_mode")
			os.Exit(1)
		}

	case "unset", "del", "remove", "rm":
		if len(args) < 2 {
			ui.Fail("Usage: stm config unset <key_name>")
			os.Exit(1)
		}
		keyName := strings.ToLower(args[1])
		switch keyName {
		case "hubcap", "hubcap_key", "hubcap_api_key":
			if err := config.SetHubcapKey(""); err != nil {
				ui.Fail(fmt.Sprintf("Failed to remove Hubcap key: %v", err))
				os.Exit(1)
			}
			ui.Pass("✓ Hubcap API Key removed.")
		case "ryuu", "ryuu_key", "ryuu_auth_key":
			if err := config.SetRyuuKey(""); err != nil {
				ui.Fail(fmt.Sprintf("Failed to remove Ryuu auth key: %v", err))
				os.Exit(1)
			}
			ui.Pass("✓ Ryuu Auth Key removed.")
		case "steam_api_key", "steam_key", "steam":
			if err := config.SetSteamAPIKey(""); err != nil {
				ui.Fail(fmt.Sprintf("Failed to remove Steam API key: %v", err))
				os.Exit(1)
			}
			ui.Pass("✓ Steam Web API Key removed.")
		case "luatools", "luatools_token", "lua_tools_token":
			if err := config.SetLuaToolsSession("", "", 0); err != nil {
				ui.Fail(fmt.Sprintf("Failed to remove lua.tools token: %v", err))
				os.Exit(1)
			}
			ui.Pass("✓ lua.tools Access Token removed.")
		case "metadata_priority", "metadata", "priority":
			if err := config.SetMetadataPriority(""); err != nil {
				ui.Fail(err.Error())
				os.Exit(1)
			}
			ui.Pass("✓ Metadata priority reset to hubcap.")
		case "hubcap_budget_mode", "hubcap_budget", "budget_mode":
			if err := config.SetHubcapBudgetMode(""); err != nil {
				ui.Fail(err.Error())
				os.Exit(1)
			}
			ui.Pass("✓ Hubcap budget mode reset to hybrid.")
		default:
			ui.Fail(fmt.Sprintf("Unknown configuration key: %s", keyName))
			os.Exit(1)
		}

	default:
		ui.Fail(fmt.Sprintf("Unknown config subcommand: %s. Use 'stm config get' or 'stm config set <key> <val>'.", subcmd))
		os.Exit(1)
	}
}
