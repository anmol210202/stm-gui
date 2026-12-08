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

// Severity represents the diagnostic outcome of a single health check.
type Severity string

const (
	SeverityPass Severity = "pass"
	SeverityInfo Severity = "info"
	SeverityWarn Severity = "warn"
	SeverityFail Severity = "fail"
)

// Action describes a remediation step or hint for a diagnostic check.
type Action struct {
	Label   string `json:"label,omitempty"`
	Command string `json:"command,omitempty"`
	Text    string `json:"text,omitempty"`
}

// Check captures one structured diagnostic item from Diagnose.
type Check struct {
	ID           string   `json:"id"`
	Category     string   `json:"category"`
	Title        string   `json:"title,omitempty"`
	Detail       string   `json:"detail"`
	Severity     Severity `json:"severity"`
	CountedIssue bool     `json:"counted_issue"`
	Actions      []Action `json:"actions,omitempty"`

	highlightDetail bool
}

// Report contains all diagnostic checks and the total counted issue tally.
type Report struct {
	Checks     []Check `json:"checks"`
	IssueCount int     `json:"issue_count"`
	Healthy    bool    `json:"healthy"`
}

func (r *Report) add(check Check) {
	if check.CountedIssue {
		r.IssueCount++
	}
	r.Checks = append(r.Checks, check)
}

// Diagnose runs all read-only environment health checks and returns structured results.
func Diagnose() Report {
	var rep Report

	sdir, err := steam.FindSteamDir()
	if err == nil && sdir != "" {
		rep.add(Check{
			ID:              "steam.dir",
			Category:        "steam",
			Title:           "Steam Root Directory",
			Detail:          sdir,
			Severity:        SeverityPass,
			highlightDetail: true,
		})
	} else {
		rep.add(Check{
			ID:           "steam.dir",
			Category:     "steam",
			Detail:       "Steam root directory could not be located!",
			Severity:     SeverityFail,
			CountedIssue: true,
		})
	}

	if sdir != "" {
		pkgDir := filepath.Join(sdir, "package")
		testFile := filepath.Join(pkgDir, ".stm_test_write")
		if err := os.WriteFile(testFile, []byte(""), 0644); err == nil {
			_ = os.Remove(testFile)
			rep.add(Check{
				ID:       "steam.package_dir",
				Category: "steam",
				Title:    "Package Directory",
				Detail:   "Writable (updates permitted)",
				Severity: SeverityPass,
			})
		} else {
			rep.add(Check{
				ID:           "steam.package_dir",
				Category:     "steam",
				Title:        "Package Directory",
				Detail:       "Read-only (locked by Steam.cfg/rollback)",
				Severity:     SeverityWarn,
				CountedIssue: true,
				Actions:      []Action{{Text: "Run 'stm system doctor --fix' to unlock package folder.", Command: "stm system doctor --fix"}},
			})
		}

		if steam.HasBlockingSteamCfg(sdir) {
			rep.add(Check{
				ID:           "steam.cfg",
				Category:     "steam",
				Title:        "Steam Client Updates",
				Detail:       "Inhibited by steam.cfg (may cause SteamOS updater error 40)",
				Severity:     SeverityWarn,
				CountedIssue: true,
				Actions:      []Action{{Text: "Run 'stm system doctor --fix' to remove update inhibitors.", Command: "stm system doctor --fix"}},
			})
		} else {
			rep.add(Check{
				ID:       "steam.cfg",
				Category: "steam",
				Title:    "Steam.cfg",
				Detail:   "Clean (no update inhibitors)",
				Severity: SeverityPass,
			})
		}
	}

	if steam.IsSteamRunning() {
		if steam.IsSLSsteamInjectedInRunningSteam() {
			rep.add(Check{
				ID:       "steam.process",
				Category: "hooks",
				Title:    "Running Steam Process",
				Detail:   "SLSsteam hook actively loaded in memory",
				Severity: SeverityPass,
			})
			if steam.IsCloudRedirectInjectedInRunningSteam() {
				rep.add(Check{
					ID:       "steam.cloud_process",
					Category: "hooks",
					Title:    "Running Steam Cloud",
					Detail:   "CloudRedirect hook actively loaded in memory",
					Severity: SeverityPass,
				})
			}
		} else {
			rep.add(Check{
				ID:           "steam.process",
				Category:     "hooks",
				Title:        "Running Steam Process",
				Detail:       "UNHOOKED! (SLSsteam.so missing from process memory)",
				Severity:     SeverityFail,
				CountedIssue: true,
				Actions: []Action{
					{Text: "Steam was launched directly (e.g. via /usr/games/steam) bypassing LD_AUDIT."},
					{Text: "Newly added games will NOT appear in your library until Steam is restarted via 'stm system launch'.", Command: "stm system launch"},
				},
			})
		}
	} else {
		rep.add(Check{
			ID:       "steam.process",
			Category: "hooks",
			Title:    "Steam Process",
			Detail:   "Not running (in-memory hook check skipped)",
			Severity: SeverityInfo,
		})
	}

	targetArch := steam.DetectSteamArch(sdir)

	audit := filepath.Join(paths.SLSsteamInstallDir(), "SLSsteam.so")
	if err := install.VerifyAceSLSHook(audit); err != nil {
		rep.add(Check{
			ID:           "slssteam.hook",
			Category:     "hooks",
			Title:        "SLSsteam Hook",
			Detail:       fmt.Sprintf("Invalid official hook at %s (%v)", audit, err),
			Severity:     SeverityFail,
			CountedIssue: true,
			Actions:      []Action{{Text: fmt.Sprintf("Run 'stm system doctor --fix' to restore the official %s hook.", targetArch), Command: "stm system doctor --fix"}},
		})
	} else {
		rep.add(Check{
			ID:       "slssteam.hook",
			Category: "hooks",
			Title:    "SLSsteam Hook",
			Detail:   "Official AceSLS hook installed (ELF 64-bit)",
			Severity: SeverityPass,
		})
	}

	officialShim := filepath.Join(paths.SLSsteamInstallDir(), "path/steam")
	if fi, err := os.Stat(officialShim); err == nil && !fi.IsDir() && fi.Mode()&0111 != 0 {
		if err := install.VerifyOfficialSLSWrapper(officialShim); err != nil {
			rep.add(Check{
				ID:           "slssteam.wrapper",
				Category:     "hooks",
				Title:        "Official Launcher Wrapper",
				Detail:       fmt.Sprintf("Invalid wrapper at %s (%v)", officialShim, err),
				Severity:     SeverityFail,
				CountedIssue: true,
				Actions:      []Action{{Text: "Run 'stm system doctor --fix' to restore the official SLSsteam launcher wrapper.", Command: "stm system doctor --fix"}},
			})
		} else {
			rep.add(Check{
				ID:       "slssteam.wrapper",
				Category: "hooks",
				Title:    "Official Launcher Wrapper",
				Detail:   fmt.Sprintf("Wired at %s", officialShim),
				Severity: SeverityPass,
			})
		}
	} else {
		rep.add(Check{
			ID:           "slssteam.wrapper",
			Category:     "hooks",
			Title:        "Official Launcher Wrapper",
			Detail:       fmt.Sprintf("Missing or not executable at %s", officialShim),
			Severity:     SeverityWarn,
			CountedIssue: true,
			Actions:      []Action{{Text: "Run 'stm system doctor --fix' to restore the official SLSsteam launcher wrapper.", Command: "stm system doctor --fix"}},
		})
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
		rep.add(Check{
			ID:           "slssteam.config",
			Category:     "config",
			Title:        "SLSsteam Config",
			Detail:       fmt.Sprintf("Missing (%s)", filepath.Join(paths.ConfigHome(), "SLSsteam/config.yaml")),
			Severity:     SeverityWarn,
			CountedIssue: true,
		})
	} else {
		if apiEnabled {
			rep.add(Check{
				ID:       "slssteam.api_flag",
				Category: "config",
				Title:    "SLSsteam API",
				Detail:   "Enabled (API: yes)",
				Severity: SeverityPass,
			})
		} else {
			rep.add(Check{
				ID:           "slssteam.api_flag",
				Category:     "config",
				Title:        "SLSsteam API",
				Detail:       "Not enabled (API: yes is required)",
				Severity:     SeverityWarn,
				CountedIssue: true,
			})
		}
		if updatesDisabled {
			rep.add(Check{
				ID:       "slssteam.disable_updates",
				Category: "config",
				Title:    "Steam Client Updates",
				Detail:   "Disabled (DisableUpdates: yes)",
				Severity: SeverityPass,
			})
		} else {
			rep.add(Check{
				ID:           "slssteam.disable_updates",
				Category:     "config",
				Title:        "Steam Client Updates",
				Detail:       "Not disabled (DisableUpdates: yes is required)",
				Severity:     SeverityWarn,
				CountedIssue: true,
			})
		}
	}

	if err := nativeplugins.Verify(); err != nil {
		rep.add(Check{
			ID:           "slssteam.plugins",
			Category:     "plugins",
			Title:        "Native Download Plugins",
			Detail:       err.Error(),
			Severity:     SeverityWarn,
			CountedIssue: true,
		})
	} else {
		rep.add(Check{
			ID:       "slssteam.plugins",
			Category: "plugins",
			Title:    "Native Download Plugins",
			Detail:   "Pinned AceSLS plugin set deployed",
			Severity: SeverityPass,
		})
	}

	metadataStatus := metadata.MetadataStatusSnapshot()
	rep.add(Check{
		ID:       "metadata.cache",
		Category: "metadata",
		Title:    "Metadata Cache",
		Detail: fmt.Sprintf("Hubcap %d fresh/%d stale, lua.tools %d fresh/%d stale, Ryuu %d fresh/%d stale",
			metadataStatus.Hubcap.Fresh, metadataStatus.Hubcap.Stale, metadataStatus.LuaTools.Fresh, metadataStatus.LuaTools.Stale,
			metadataStatus.Ryuu.Fresh, metadataStatus.Ryuu.Stale),
		Severity: SeverityInfo,
	})
	rep.add(Check{
		ID:       "metadata.budget",
		Category: "metadata",
		Title:    "Metadata Budget",
		Detail: fmt.Sprintf("Hubcap %d/%d, lua.tools %d/%d, Ryuu %d/%d revalidations today",
			metadataStatus.HubcapRequests, metadata.DailyRefreshLimitFor(config.MetadataPriorityHubcap),
			metadataStatus.LuaToolsRequests, metadata.DailyRefreshLimitFor(config.MetadataPriorityLuaTools),
			metadataStatus.RyuuRequests, metadata.DailyRefreshLimitFor(config.MetadataPriorityRyuu)),
		Severity: SeverityInfo,
	})
	rep.add(Check{
		ID:       "metadata.priority",
		Category: "metadata",
		Title:    "Metadata Priority",
		Detail:   config.GetMetadataPriority(),
		Severity: SeverityInfo,
	})
	if state, err := config.LoadState(); err == nil && state.LastMetadataFallback != "" {
		rep.add(Check{
			ID:       "metadata.fallback",
			Category: "metadata",
			Title:    "Last Metadata Fallback",
			Detail:   state.LastMetadataFallback,
			Severity: SeverityInfo,
		})
	}

	preflightRep := preflight.Evaluate(preflight.Options{})
	for _, check := range preflightRep.Checks {
		severity := SeverityInfo
		counted := false
		switch check.Severity {
		case preflight.Blocking:
			severity = SeverityWarn
			counted = true
		case preflight.Warning:
			severity = SeverityWarn
		}
		var actions []Action
		for _, action := range check.Actions {
			if action.Command != "" {
				actions = append(actions, Action{
					Label:   action.Label,
					Command: action.Command,
					Text:    fmt.Sprintf("%s: %s", action.Label, action.Command),
				})
			}
		}
		rep.add(Check{
			ID:           "preflight." + check.ID,
			Category:     "preflight",
			Title:        check.Title,
			Detail:       check.Detail,
			Severity:     severity,
			CountedIssue: counted,
			Actions:      actions,
		})
	}

	if slsapi.IsPipeAvailable() {
		rep.add(Check{
			ID:       "slssteam.pipe",
			Category: "hooks",
			Title:    "SLSsteam API File",
			Detail:   fmt.Sprintf("Available at %s", slsapi.GetPipePath()),
			Severity: SeverityPass,
		})
	} else {
		rep.add(Check{
			ID:           "slssteam.pipe",
			Category:     "hooks",
			Title:        "SLSsteam API File",
			Detail:       fmt.Sprintf("Not available at %s", slsapi.GetPipePath()),
			Severity:     SeverityWarn,
			CountedIssue: true,
			Actions:      []Action{{Text: "Launch Steam via 'stm system launch' with API: yes to activate the API file.", Command: "stm system launch"}},
		})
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
				rep.add(Check{
					ID:           "cloud.hook",
					Category:     "cloud",
					Title:        "CloudRedirect Hook",
					Detail:       fmt.Sprintf("Architecture mismatch (ELF %d-bit on %s Steam - hook will be skipped)", arch, targetArch),
					Severity:     SeverityWarn,
					CountedIssue: true,
					Actions:      []Action{{Text: fmt.Sprintf("Run 'stm system doctor --fix' to install the matching %s CloudRedirect hook.", targetArch), Command: "stm system doctor --fix"}},
				})
			} else {
				rep.add(Check{
					ID:       "cloud.hook",
					Category: "cloud",
					Title:    "CloudRedirect Hook",
					Detail:   fmt.Sprintf("Installed (ELF %d-bit cloud sync)", arch),
					Severity: SeverityPass,
				})
			}
		} else {
			rep.add(Check{
				ID:       "cloud.hook",
				Category: "cloud",
				Title:    "CloudRedirect Hook",
				Detail:   "Installed",
				Severity: SeverityPass,
			})
		}
	} else {
		rep.add(Check{
			ID:       "cloud.hook",
			Category: "cloud",
			Title:    "CloudRedirect Hook",
			Detail:   "Not installed",
			Severity: SeverityInfo,
		})
	}

	saveStatus := assurance.CheckSaves()
	if saveStatus.Ready {
		account := saveStatus.AccountID
		if account == "" {
			account = "account not yet discovered"
		}
		rep.add(Check{
			ID:       "cloud.saves",
			Category: "cloud",
			Title:    "Cloud Saves",
			Detail:   fmt.Sprintf("CloudRedirect ready (%s)", account),
			Severity: SeverityPass,
		})
	} else {
		for idx, issue := range saveStatus.Issues {
			rep.add(Check{
				ID:           fmt.Sprintf("cloud.saves.issue.%d", idx),
				Category:     "cloud",
				Title:        "Cloud Saves",
				Detail:       issue,
				Severity:     SeverityWarn,
				CountedIssue: true,
				Actions:      []Action{{Text: "Saves are a hard requirement; run 'stm system doctor --fix', then restart Steam via ~/.local/bin/steam.", Command: "stm system doctor --fix"}},
			})
		}
	}
	for idx, warning := range saveStatus.Warnings {
		rep.add(Check{
			ID:       fmt.Sprintf("cloud.saves.warning.%d", idx),
			Category: "cloud",
			Title:    "Cloud Saves",
			Detail:   warning,
			Severity: SeverityInfo,
		})
	}

	wrapperBin := wrapper.GetWrapperPath()
	if fi, err := os.Stat(wrapperBin); err == nil && (fi.Mode()&0111 != 0) {
		rep.add(Check{
			ID:              "launcher.wrapper",
			Category:        "environment",
			Title:           "Universal Launcher",
			Detail:          fmt.Sprintf("Installed at %s", wrapperBin),
			Severity:        SeverityPass,
			highlightDetail: true,
		})
	} else {
		rep.add(Check{
			ID:           "launcher.wrapper",
			Category:     "environment",
			Title:        "Universal Launcher",
			Detail:       "Not deployed in ~/.local/bin/steam",
			Severity:     SeverityWarn,
			CountedIssue: true,
		})
	}

	if wrapper.IsLocalBinInPath() {
		rep.add(Check{
			ID:       "env.path_precedence",
			Category: "environment",
			Title:    "PATH Precedence",
			Detail:   fmt.Sprintf("%s is present in $PATH", wrapper.GetLocalBinDir()),
			Severity: SeverityPass,
		})
	} else {
		rep.add(Check{
			ID:           "env.path_precedence",
			Category:     "environment",
			Title:        "PATH Precedence",
			Detail:       fmt.Sprintf("%s is NOT in your $PATH!", wrapper.GetLocalBinDir()),
			Severity:     SeverityWarn,
			CountedIssue: true,
			Actions:      []Action{{Text: `Add 'export PATH="$HOME/.local/bin:$PATH"' to your ~/.bashrc or ~/.zshrc`}},
		})
	}

	steamLookPath, err := exec.LookPath("steam")
	if err == nil {
		realLookPath, _ := filepath.EvalSymlinks(steamLookPath)
		realWrapperBin, _ := filepath.EvalSymlinks(wrapperBin)
		if steamLookPath == wrapperBin || realLookPath == realWrapperBin || realLookPath == wrapperBin {
			rep.add(Check{
				ID:       "env.path_resolution",
				Category: "environment",
				Title:    "PATH Resolution",
				Detail:   fmt.Sprintf("'steam' correctly resolves to %s", wrapperBin),
				Severity: SeverityPass,
			})
		} else {
			rep.add(Check{
				ID:           "env.path_resolution",
				Category:     "environment",
				Title:        "PATH Shadowing",
				Detail:       fmt.Sprintf("'steam' resolves to %s instead of %s!", steamLookPath, wrapperBin),
				Severity:     SeverityWarn,
				CountedIssue: true,
				Actions:      []Action{{Text: "System/distro launcher is taking precedence. Run 'stm system doctor --fix' to update shell profiles.", Command: "stm system doctor --fix"}},
			})
		}
	} else {
		rep.add(Check{
			ID:           "env.path_resolution",
			Category:     "environment",
			Title:        "PATH Resolution",
			Detail:       "'steam' binary not found in $PATH",
			Severity:     SeverityWarn,
			CountedIssue: true,
		})
	}

	if wrapper.IsSystemdRunning() {
		envDropin := filepath.Join(paths.ConfigHome(), "environment.d/60-stm.conf")
		if _, err := os.Stat(envDropin); err == nil {
			rep.add(Check{
				ID:       "env.systemd_dropin",
				Category: "environment",
				Title:    "Session Environment",
				Detail:   fmt.Sprintf("%s present (Gamescope/systemd support)", envDropin),
				Severity: SeverityPass,
			})
		} else {
			rep.add(Check{
				ID:           "env.systemd_dropin",
				Category:     "environment",
				Title:        "Session Environment",
				Detail:       fmt.Sprintf("%s missing (Gaming Mode sessions may bypass ~/.local/bin)", envDropin),
				Severity:     SeverityWarn,
				CountedIssue: true,
				Actions:      []Action{{Text: "Run 'stm system doctor --fix' to deploy session environment dropin.", Command: "stm system doctor --fix"}},
			})
		}
	}

	if _, err := os.Stat(wrapper.SteamOSLauncherPath); err == nil {
		steamosDropin := filepath.Join(paths.ConfigHome(), "systemd/user/steam-launcher.service.d/60-stm.conf")
		if _, err := os.Stat(steamosDropin); err == nil {
			rep.add(Check{
				ID:       "env.steamos_dropin",
				Category: "environment",
				Title:    "SteamOS Launcher Override",
				Detail:   "Active (prevents Gaming Mode bypass)",
				Severity: SeverityPass,
			})
		} else {
			rep.add(Check{
				ID:           "env.steamos_dropin",
				Category:     "environment",
				Title:        "SteamOS Launcher Override",
				Detail:       fmt.Sprintf("Missing (%s)", steamosDropin),
				Severity:     SeverityWarn,
				CountedIssue: true,
				Actions:      []Action{{Text: "Run 'stm system doctor --fix' to ensure SteamOS Gaming Mode uses stm.", Command: "stm system doctor --fix"}},
			})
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
					rep.add(Check{
						ID:       "achievements.schemas",
						Category: "achievements",
						Title:    "Achievement Schemas",
						Detail:   fmt.Sprintf("%d of %d installed game(s) rely on SLSsteam launch-time fetch", missingCount, len(appIDs)),
						Severity: SeverityInfo,
					})
				} else {
					rep.add(Check{
						ID:       "achievements.schemas",
						Category: "achievements",
						Title:    "Achievement Schemas",
						Detail:   fmt.Sprintf("%d of %d installed game(s) missing local schema (run 'stm game achievements' or enable MaxSchemaTries)", missingCount, len(appIDs)),
						Severity: SeverityWarn,
					})
				}
			} else {
				rep.add(Check{
					ID:       "achievements.schemas",
					Category: "achievements",
					Title:    "Achievement Schemas",
					Detail:   fmt.Sprintf("Up-to-date across installed library (%d games)", len(appIDs)),
					Severity: SeverityPass,
				})
			}
		}
	}

	rep.Healthy = rep.IssueCount == 0
	return rep
}

func formatCheckLine(c Check) string {
	if c.Title == "" {
		return c.Detail
	}
	detail := c.Detail
	if c.highlightDetail {
		if strings.HasPrefix(detail, "Installed at ") {
			pathPart := strings.TrimPrefix(detail, "Installed at ")
			detail = fmt.Sprintf("Installed at %s%s%s", ui.Sky, pathPart, ui.Reset)
		} else {
			detail = fmt.Sprintf("%s%s%s", ui.Sky, detail, ui.Reset)
		}
	}
	return fmt.Sprintf("%s%s:%s %s", ui.Bold, c.Title, ui.Reset, detail)
}

// RunDoctor executes system diagnostics, prints the formatted report to stdout, and returns the issue count.
func RunDoctor() int {
	ui.Header("System Diagnostics & Health Check")
	rep := Diagnose()

	for _, check := range rep.Checks {
		line := formatCheckLine(check)
		switch check.Severity {
		case SeverityPass:
			ui.Pass(line)
		case SeverityFail:
			ui.Fail(line)
		case SeverityWarn:
			ui.Warn(line)
		default:
			ui.Info(line)
		}
		for _, action := range check.Actions {
			if action.Text != "" {
				fmt.Printf("        %s→ %s%s\n", ui.Subtext, action.Text, ui.Reset)
			} else if action.Command != "" {
				fmt.Printf("        %s→ %s: %s%s\n", ui.Subtext, action.Label, action.Command, ui.Reset)
			}
		}
	}

	ui.Footer()

	if rep.IssueCount == 0 {
		fmt.Printf(" %s✔%s  %s%sAll diagnostic checks passed! Your Steam installation is healthy.%s\n\n", ui.Green, ui.Reset, ui.Bold, ui.Green, ui.Reset)
	} else {
		fmt.Printf(" %s!%s  %sDoctor detected %d potential issue(s). Run 'stm system doctor --fix' to auto-repair.%s\n\n", ui.Yellow, ui.Reset, ui.Yellow, rep.IssueCount, ui.Reset)
	}
	return rep.IssueCount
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
