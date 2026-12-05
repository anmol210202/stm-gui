package doctor

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"stm/internal/assurance"
	"stm/internal/cheevo"
	"stm/internal/config"
	"stm/internal/install"
	"stm/internal/metadata"
	"stm/internal/nativeplugins"
	"stm/internal/paths"
	"stm/internal/preflight"
	"stm/internal/slsapi"
	"stm/internal/steam"
	"stm/internal/ui"
	"stm/internal/wrapper"
)

func RunDoctor() int {
	ui.Header("System Diagnostics & Health Check")
	issues := 0

	sdir, err := steam.FindSteamDir()
	if err == nil && sdir != "" {
		ui.Pass(fmt.Sprintf("%sSteam Root Directory:%s %s%s%s", ui.Bold, ui.Reset, ui.Sky, sdir, ui.Reset))
	} else {
		ui.Fail("Steam root directory could not be located!")
		issues++
	}

	if sdir != "" {
		pkgDir := filepath.Join(sdir, "package")
		testFile := filepath.Join(pkgDir, ".stm_test_write")
		if err := os.WriteFile(testFile, []byte(""), 0644); err == nil {
			_ = os.Remove(testFile)
			ui.Pass(fmt.Sprintf("%sPackage Directory:%s Writable (updates permitted)", ui.Bold, ui.Reset))
		} else {
			ui.Warn(fmt.Sprintf("%sPackage Directory:%s Read-only (locked by Steam.cfg/rollback)", ui.Bold, ui.Reset))
			fmt.Printf("        %s→ Run 'stm system doctor --fix' to unlock package folder.%s\n", ui.Subtext, ui.Reset)
			issues++
		}

		if steam.HasBlockingSteamCfg(sdir) {
			ui.Warn(fmt.Sprintf("%sSteam Client Updates:%s Inhibited by steam.cfg (may cause SteamOS updater error 40)", ui.Bold, ui.Reset))
			fmt.Printf("        %s→ Run 'stm system doctor --fix' to remove update inhibitors.%s\n", ui.Subtext, ui.Reset)
			issues++
		} else {
			ui.Pass(fmt.Sprintf("%sSteam.cfg:%s Clean (no update inhibitors)", ui.Bold, ui.Reset))
		}
	}

	if steam.IsSteamRunning() {
		if steam.IsSLSsteamInjectedInRunningSteam() {
			ui.Pass(fmt.Sprintf("%sRunning Steam Process:%s SLSsteam hook actively loaded in memory", ui.Bold, ui.Reset))
			if steam.IsCloudRedirectInjectedInRunningSteam() {
				ui.Pass(fmt.Sprintf("%sRunning Steam Cloud:%s CloudRedirect hook actively loaded in memory", ui.Bold, ui.Reset))
			}
		} else {
			ui.Fail(fmt.Sprintf("%sRunning Steam Process:%s UNHOOKED! (SLSsteam.so missing from process memory)", ui.Bold, ui.Reset))
			fmt.Printf("        %s→ Steam was launched directly (e.g. via /usr/games/steam) bypassing LD_AUDIT.%s\n", ui.Subtext, ui.Reset)
			fmt.Printf("        %s→ Newly added games will NOT appear in your library until Steam is restarted via 'stm system launch'.%s\n", ui.Subtext, ui.Reset)
			issues++
		}
	} else {
		ui.Info(fmt.Sprintf("%sSteam Process:%s Not running (in-memory hook check skipped)", ui.Bold, ui.Reset))
	}

	targetArch := steam.DetectSteamArch(sdir)

	audit := filepath.Join(paths.SLSsteamInstallDir(), "SLSsteam.so")
	if err := install.VerifyAceSLSHook(audit); err != nil {
		ui.Fail(fmt.Sprintf("%sSLSsteam Hook:%s Invalid official hook at %s (%v)", ui.Bold, ui.Reset, audit, err))
		fmt.Printf("        %s→ Run 'stm system doctor --fix' to restore the official %s hook.%s\n", ui.Subtext, targetArch, ui.Reset)
		issues++
	} else {
		ui.Pass(fmt.Sprintf("%sSLSsteam Hook:%s Official AceSLS hook installed (ELF 64-bit)", ui.Bold, ui.Reset))
	}

	officialShim := filepath.Join(paths.SLSsteamInstallDir(), "path/steam")
	if fi, err := os.Stat(officialShim); err == nil && !fi.IsDir() && fi.Mode()&0111 != 0 {
		if err := install.VerifyOfficialSLSWrapper(officialShim); err != nil {
			ui.Fail(fmt.Sprintf("%sOfficial Launcher Wrapper:%s Invalid wrapper at %s (%v)", ui.Bold, ui.Reset, officialShim, err))
			fmt.Printf("        %s→ Run 'stm system doctor --fix' to restore the official SLSsteam launcher wrapper.%s\n", ui.Subtext, ui.Reset)
			issues++
		} else {
			ui.Pass(fmt.Sprintf("%sOfficial Launcher Wrapper:%s Wired at %s", ui.Bold, ui.Reset, officialShim))
		}
	} else {
		ui.Warn(fmt.Sprintf("%sOfficial Launcher Wrapper:%s Missing or not executable at %s", ui.Bold, ui.Reset, officialShim))
		fmt.Printf("        %s→ Run 'stm system doctor --fix' to restore the official SLSsteam launcher wrapper.%s\n", ui.Subtext, ui.Reset)
		issues++
	}

	apiEnabled, updatesDisabled, configFound := false, false, false
	for _, cp := range slsConfigPaths() {
		data, err := os.ReadFile(cp)
		if err != nil {
			continue
		}
		configFound = true
		apiEnabled = apiEnabled || configFlagEnabled(string(data), "API")
		updatesDisabled = updatesDisabled || configFlagEnabled(string(data), "DisableUpdates")
	}
	if !configFound {
		ui.Warn(fmt.Sprintf("%sSLSsteam Config:%s Missing (%s)", ui.Bold, ui.Reset, filepath.Join(paths.ConfigHome(), "SLSsteam/config.yaml")))
		issues++
	} else {
		if apiEnabled {
			ui.Pass(fmt.Sprintf("%sSLSsteam API:%s Enabled (API: yes)", ui.Bold, ui.Reset))
		} else {
			ui.Warn(fmt.Sprintf("%sSLSsteam API:%s Not enabled (API: yes is required)", ui.Bold, ui.Reset))
			issues++
		}
		if updatesDisabled {
			ui.Pass(fmt.Sprintf("%sSteam Client Updates:%s Disabled (DisableUpdates: yes)", ui.Bold, ui.Reset))
		} else {
			ui.Warn(fmt.Sprintf("%sSteam Client Updates:%s Not disabled (DisableUpdates: yes is required)", ui.Bold, ui.Reset))
			issues++
		}
	}

	if err := nativeplugins.Verify(); err != nil {
		ui.Warn(fmt.Sprintf("%sNative Download Plugins:%s %v", ui.Bold, ui.Reset, err))
		issues++
	} else {
		ui.Pass(fmt.Sprintf("%sNative Download Plugins:%s Pinned AceSLS plugin set deployed", ui.Bold, ui.Reset))
	}

	metadataStatus := metadata.MetadataStatusSnapshot()
	ui.Info(fmt.Sprintf("%sMetadata Cache:%s Hubcap %d fresh/%d stale, lua.tools %d fresh/%d stale, Ryuu %d fresh/%d stale", ui.Bold, ui.Reset,
		metadataStatus.Hubcap.Fresh, metadataStatus.Hubcap.Stale, metadataStatus.LuaTools.Fresh, metadataStatus.LuaTools.Stale,
		metadataStatus.Ryuu.Fresh, metadataStatus.Ryuu.Stale))
	ui.Info(fmt.Sprintf("%sMetadata Budget:%s Hubcap %d/%d, lua.tools %d/%d, Ryuu %d/%d revalidations today", ui.Bold, ui.Reset,
		metadataStatus.HubcapRequests, metadata.DailyRefreshLimitFor(config.MetadataPriorityHubcap),
		metadataStatus.LuaToolsRequests, metadata.DailyRefreshLimitFor(config.MetadataPriorityLuaTools),
		metadataStatus.RyuuRequests, metadata.DailyRefreshLimitFor(config.MetadataPriorityRyuu)))
	ui.Info(fmt.Sprintf("%sMetadata Priority:%s %s", ui.Bold, ui.Reset, config.GetMetadataPriority()))
	if state, err := config.LoadState(); err == nil && state.LastMetadataFallback != "" {
		ui.Info(fmt.Sprintf("%sLast Metadata Fallback:%s %s", ui.Bold, ui.Reset, state.LastMetadataFallback))
	}

	report := preflight.Evaluate(preflight.Options{})
	for _, check := range report.Checks {
		line := fmt.Sprintf("%s%s:%s %s", ui.Bold, check.Title, ui.Reset, check.Detail)
		switch check.Severity {
		case preflight.Blocking:
			ui.Warn(line)
			issues++
		case preflight.Warning:
			ui.Warn(line)
		default:
			ui.Info(line)
		}
		for _, action := range check.Actions {
			if action.Command != "" {
				fmt.Printf("        %s→ %s: %s%s\n", ui.Subtext, action.Label, action.Command, ui.Reset)
			}
		}
	}

	if slsapi.IsPipeAvailable() {
		ui.Pass(fmt.Sprintf("%sSLSsteam API File:%s Available at %s", ui.Bold, ui.Reset, slsapi.GetPipePath()))
	} else {
		ui.Warn(fmt.Sprintf("%sSLSsteam API File:%s Not available at %s", ui.Bold, ui.Reset, slsapi.GetPipePath()))
		fmt.Printf("        %s→ Launch Steam via 'stm system launch' with API: yes to activate the API file.%s\n", ui.Subtext, ui.Reset)
		issues++
	}

	crCandidates := []string{
		filepath.Join(paths.CloudRedirectInstallDir(), "x86_64/cloud_redirect.so"),
		filepath.Join(paths.CloudRedirectInstallDir(), "cloud_redirect.so"),
	}
	crSo := ""
	for _, candidate := range crCandidates {
		if fi, err := os.Stat(candidate); err == nil && !fi.IsDir() {
			crSo = candidate
			break
		}
	}
	if crSo != "" {
		arch, err := steam.DetectElfClass(crSo)
		if err == nil {
			if (targetArch == "x86_64" && arch == 32) || (targetArch == "i686" && arch == 64) {
				ui.Warn(fmt.Sprintf("%sCloudRedirect Hook:%s Architecture mismatch (ELF %d-bit on %s Steam - hook will be skipped)", ui.Bold, ui.Reset, arch, targetArch))
				fmt.Printf("        %s→ Run 'stm system doctor --fix' to install the matching %s CloudRedirect hook.%s\n", ui.Subtext, targetArch, ui.Reset)
				issues++
			} else {
				ui.Pass(fmt.Sprintf("%sCloudRedirect Hook:%s Installed (ELF %d-bit cloud sync)", ui.Bold, ui.Reset, arch))
			}
		} else {
			ui.Pass(fmt.Sprintf("%sCloudRedirect Hook:%s Installed", ui.Bold, ui.Reset))
		}
	} else {
		ui.Info(fmt.Sprintf("%sCloudRedirect Hook:%s Not installed", ui.Bold, ui.Reset))
	}

	saveStatus := assurance.CheckSaves()
	if saveStatus.Ready {
		account := saveStatus.AccountID
		if account == "" {
			account = "account not yet discovered"
		}
		ui.Pass(fmt.Sprintf("%sCloud Saves:%s CloudRedirect ready (%s)", ui.Bold, ui.Reset, account))
	} else {
		for _, issue := range saveStatus.Issues {
			ui.Warn(fmt.Sprintf("%sCloud Saves:%s %s", ui.Bold, ui.Reset, issue))
			fmt.Printf("        %s→ Saves are a hard requirement; run 'stm system doctor --fix', then restart Steam via ~/.local/bin/steam.%s\n", ui.Subtext, ui.Reset)
			issues++
		}
	}
	for _, warning := range saveStatus.Warnings {
		ui.Info(fmt.Sprintf("%sCloud Saves:%s %s", ui.Bold, ui.Reset, warning))
	}

	wrapperBin := wrapper.GetWrapperPath()
	if fi, err := os.Stat(wrapperBin); err == nil && (fi.Mode()&0111 != 0) {
		ui.Pass(fmt.Sprintf("%sUniversal Launcher:%s Installed at %s%s%s", ui.Bold, ui.Reset, ui.Sky, wrapperBin, ui.Reset))
	} else {
		ui.Warn(fmt.Sprintf("%sUniversal Launcher:%s Not deployed in ~/.local/bin/steam", ui.Bold, ui.Reset))
		issues++
	}

	if wrapper.IsLocalBinInPath() {
		ui.Pass(fmt.Sprintf("%sPATH Precedence:%s %s is present in $PATH", ui.Bold, ui.Reset, wrapper.GetLocalBinDir()))
	} else {
		ui.Warn(fmt.Sprintf("%sPATH Precedence:%s %s is NOT in your $PATH!", ui.Bold, ui.Reset, wrapper.GetLocalBinDir()))
		fmt.Printf("        %s→ Add 'export PATH=\"$HOME/.local/bin:$PATH\"' to your ~/.bashrc or ~/.zshrc%s\n", ui.Subtext, ui.Reset)
		issues++
	}

	steamLookPath, err := exec.LookPath("steam")
	if err == nil {
		realLookPath, _ := filepath.EvalSymlinks(steamLookPath)
		realWrapperBin, _ := filepath.EvalSymlinks(wrapperBin)
		if steamLookPath == wrapperBin || realLookPath == realWrapperBin || realLookPath == wrapperBin {
			ui.Pass(fmt.Sprintf("%sPATH Resolution:%s 'steam' correctly resolves to %s", ui.Bold, ui.Reset, wrapperBin))
		} else {
			ui.Warn(fmt.Sprintf("%sPATH Shadowing:%s 'steam' resolves to %s instead of %s!", ui.Bold, ui.Reset, steamLookPath, wrapperBin))
			fmt.Printf("        %s→ System/distro launcher is taking precedence. Run 'stm system doctor --fix' to update shell profiles.%s\n", ui.Subtext, ui.Reset)
			issues++
		}
	} else {
		ui.Warn(fmt.Sprintf("%sPATH Resolution:%s 'steam' binary not found in $PATH", ui.Bold, ui.Reset))
		issues++
	}

	if wrapper.IsSystemdRunning() {
		envDropin := filepath.Join(paths.ConfigHome(), "environment.d/60-stm.conf")
		if _, err := os.Stat(envDropin); err == nil {
			ui.Pass(fmt.Sprintf("%sSession Environment:%s %s present (Gamescope/systemd support)", ui.Bold, ui.Reset, envDropin))
		} else {
			ui.Warn(fmt.Sprintf("%sSession Environment:%s %s missing (Gaming Mode sessions may bypass ~/.local/bin)", ui.Bold, ui.Reset, envDropin))
			fmt.Printf("        %s→ Run 'stm system doctor --fix' to deploy session environment dropin.%s\n", ui.Subtext, ui.Reset)
			issues++
		}
	}

	if _, err := os.Stat(wrapper.SteamOSLauncherPath); err == nil {
		steamosDropin := filepath.Join(paths.ConfigHome(), "systemd/user/steam-launcher.service.d/60-stm.conf")
		if _, err := os.Stat(steamosDropin); err == nil {
			ui.Pass(fmt.Sprintf("%sSteamOS Launcher Override:%s Active (prevents Gaming Mode bypass)", ui.Bold, ui.Reset))
		} else {
			ui.Warn(fmt.Sprintf("%sSteamOS Launcher Override:%s Missing (%s)", ui.Bold, ui.Reset, steamosDropin))
			fmt.Printf("        %s→ Run 'stm system doctor --fix' to ensure SteamOS Gaming Mode uses stm.%s\n", ui.Subtext, ui.Reset)
			issues++
		}
	}

	if sdir != "" {
		if appIDs, err := cheevo.FindInstalledAppIDs(sdir); err == nil && len(appIDs) > 0 {
			statsDir := filepath.Join(sdir, "appcache/stats")
			missingCount := 0
			for _, appID := range appIDs {
				schemaPath := filepath.Join(statsDir, fmt.Sprintf("UserGameStatsSchema_%d.bin", appID))
				if _, err := os.Stat(schemaPath); os.IsNotExist(err) {
					missingCount++
				}
			}
			if missingCount > 0 {
				if assurance.SLSsteamSchemaFetchEnabled() {
					ui.Info(fmt.Sprintf("%sAchievement Schemas:%s %d of %d installed game(s) rely on SLSsteam launch-time fetch", ui.Bold, ui.Reset, missingCount, len(appIDs)))
				} else {
					ui.Warn(fmt.Sprintf("%sAchievement Schemas:%s %d of %d installed game(s) missing local schema (run 'stm game achievements' or enable MaxSchemaTries)", ui.Bold, ui.Reset, missingCount, len(appIDs)))
				}
			} else {
				ui.Pass(fmt.Sprintf("%sAchievement Schemas:%s Up-to-date across installed library (%d games)", ui.Bold, ui.Reset, len(appIDs)))
			}
		}
	}

	ui.Footer()

	if issues == 0 {
		fmt.Printf(" %s✔%s  %s%sAll diagnostic checks passed! Your Steam installation is healthy.%s\n\n", ui.Green, ui.Reset, ui.Bold, ui.Green, ui.Reset)
	} else {
		fmt.Printf(" %s!%s  %sDoctor detected %d potential issue(s). Run 'stm system doctor --fix' to auto-repair.%s\n\n", ui.Yellow, ui.Reset, ui.Yellow, issues, ui.Reset)
	}
	return issues
}

func slsConfigPaths() []string {
	return []string{filepath.Join(paths.ConfigHome(), "SLSsteam/config.yaml")}
}

func configFlagEnabled(content, key string) bool {
	mgr := install.ParseSLSConfig(content)
	value, ok := mgr.GetScalar(key)
	if !ok {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "yes", "true", "1", "on":
		return true
	default:
		return false
	}
}
