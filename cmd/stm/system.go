package main

import (
	"fmt"
	"os"
	"os/exec"

	"stm/internal/credits"
	"stm/internal/install"
	"stm/internal/steam"
	"stm/internal/ui"
	"stm/internal/updater"
	"stm/internal/wrapper"
)

func runGameCommand(args []string) {
	if len(args) == 0 {
		fmt.Println("Usage: stm game <search|add|plan|post|verify|remove|list|repair|achievements> [args]")
		return
	}
	switch args[0] {
	case "search":
		runSearchCommand(args[1:])
	case "add":
		runAddCommand(args[1:])
	case "plan":
		runPlanCommand(args[1:])
	case "post":
		runPostCommand(args[1:])
	case "verify":
		runVerifyCommand(args[1:])
	case "remove":
		runRemoveCommand(args[1:])
	case "list":
		runListCommand()
	case "repair", "fix":
		runAppRepairCommand(args[1:])
	case "achievements", "achievement", "cheevo":
		runCheevoCommand(args[1:])
	case "help", "-h", "--help":
		fmt.Println("Usage: stm game <search|add|plan|post|verify|remove|list|repair|achievements> [args]")
	default:
		ui.Fail(fmt.Sprintf("Unknown game command: %s", args[0]))
		os.Exit(1)
	}
}

func runSystemCommand(args []string) {
	if len(args) == 0 {
		fmt.Println("Usage: stm system <install|update|doctor|fix|status|snapshot|rollback|launch|purge> [args]")
		return
	}
	switch args[0] {
	case "install":
		runSystemInstall(args[1:])
	case "update", "upgrade":
		runSystemUpdate()
	case "doctor":
		runDoctorCommand(args[1:])
	case "fix", "repair":
		runSystemRepair()
	case "status":
		showStatus()
	case "snapshot", "backup":
		runSystemSnapshot()
	case "rollback", "restore":
		runSystemRollback()
	case "launch":
		runSystemLaunch(args[1:])
	case "purge", "uninstall":
		runPurgeCommand(args[1:])
	case "help", "-h", "--help":
		fmt.Println("Usage: stm system <install|update|doctor|fix|status|snapshot|rollback|launch|purge> [args]")
	default:
		ui.Fail(fmt.Sprintf("Unknown system command: %s", args[0]))
		os.Exit(1)
	}
}

func runSystemInstall(args []string) {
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
	fmt.Printf("     %sYou can now launch Steam via 'stm system launch' or from your application menu.%s\n\n", ui.Subtext, ui.Reset)
	credits.PrintCredits()
}

func runSystemUpdate() {
	if err := updater.RunUpdateCommand(Version); err != nil {
		os.Exit(1)
	}
	if err := install.FixEnvironment(); err != nil {
		ui.Warn(fmt.Sprintf("Post-update repair skipped: %v", err))
	}
}

func runSystemSnapshot() {
	ui.Header("Creating Safety Snapshot")
	id, err := install.CreateSnapshot()
	if err != nil {
		ui.Fail(fmt.Sprintf("Failed to create snapshot: %v", err))
		os.Exit(1)
	}
	ui.Footer()
	ui.Pass(fmt.Sprintf("Snapshot created: %s%s%s", ui.Bold, id, ui.Reset))
	fmt.Println()
}

func runSystemRollback() {
	ui.Header("Snapshot Rollback")
	ui.Info("Restoring previous hooks, sidecars, and configs...")
	if err := install.Rollback(); err != nil {
		ui.Fail(fmt.Sprintf("Rollback failed: %v", err))
		os.Exit(1)
	}
	ui.Footer()
	ui.Pass("Successfully restored previous working snapshot!")
	fmt.Println()
}

func runSystemLaunch(args []string) {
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
		return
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
		ui.Info("Tip: Run 'stm system launch --foreground' to attach live terminal logs.")
	}
	ui.Footer()
}
