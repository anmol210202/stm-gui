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
	"stm/internal/completion"
	"stm/internal/config"
	"stm/internal/credits"
	"stm/internal/doctor"
	"stm/internal/handoff"
	"stm/internal/install"
	"stm/internal/launchhook"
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
