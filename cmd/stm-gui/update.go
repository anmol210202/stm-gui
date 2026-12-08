package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"

	"stm/internal/install"
	"stm/internal/paths"
	"stm/internal/progress"
	"stm/internal/wrapper"
)

// BuildCommit can be injected via -ldflags "-X main.BuildCommit=<sha>" at build time.
var BuildCommit string

var (
	guiRepoCloneURL = "https://github.com/anmol210202/stm-gui.git"
	guiRepoBranch   = "master"
	guiCommitAPIURL = "https://api.github.com/repos/anmol210202/stm-gui/commits/master"
	guiRepoWebURL   = "https://github.com/anmol210202/stm-gui"
)

// GUIUpdateCheckResult reports whether newer commits exist on the GitHub repo.
type GUIUpdateCheckResult struct {
	CurrentVersion  string `json:"current_version"`
	LatestVersion   string `json:"latest_version,omitempty"`
	UpdateAvailable bool   `json:"update_available"`
	CommitMessage   string `json:"commit_message,omitempty"`
	RepoURL         string `json:"repo_url,omitempty"`
}

func shortSHA(sha string) string {
	s := strings.TrimSpace(sha)
	if len(s) > 7 {
		return s[:7]
	}
	return s
}

func currentBuildCommit() string {
	if c := strings.TrimSpace(BuildCommit); c != "" && c != "unknown" {
		return c
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, s := range info.Settings {
			if s.Key == "vcs.revision" && strings.TrimSpace(s.Value) != "" {
				return strings.TrimSpace(s.Value)
			}
		}
	}
	srcDir := guiSourceDir()
	if _, err := os.Stat(filepath.Join(srcDir, ".git")); err == nil {
		if out, err := exec.Command("git", "-C", srcDir, "rev-parse", "HEAD").Output(); err == nil {
			if rev := strings.TrimSpace(string(out)); rev != "" {
				return rev
			}
		}
	}
	return ""
}

func guiSourceDir() string {
	dataHome := paths.DataHome()
	if dataHome == "" {
		dataHome = filepath.Join(paths.Home(), ".local/share")
	}
	return filepath.Join(dataHome, "stm-src")
}

func formatVersionWithCommit(ver, sha string) string {
	short := shortSHA(sha)
	if short == "" {
		return "v" + strings.TrimPrefix(ver, "v")
	}
	return fmt.Sprintf("v%s (%s)", strings.TrimPrefix(ver, "v"), short)
}

func checkGUIUpdate(ctx context.Context) (GUIUpdateCheckResult, error) {
	curSHA := currentBuildCommit()
	res := GUIUpdateCheckResult{
		CurrentVersion: formatVersionWithCommit(Version, curSHA),
		RepoURL:        guiRepoWebURL,
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, guiCommitAPIURL, nil)
	if err != nil {
		return res, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "stm-gui/"+Version)

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return res, fmt.Errorf("failed to query GitHub updates: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return res, fmt.Errorf("GitHub update check returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var payload struct {
		SHA    string `json:"sha"`
		Commit struct {
			Message string `json:"message"`
		} `json:"commit"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&payload); err != nil {
		return res, fmt.Errorf("failed to decode GitHub response: %w", err)
	}

	remoteSHA := strings.TrimSpace(payload.SHA)
	if remoteSHA == "" {
		return res, fmt.Errorf("GitHub returned an empty commit SHA")
	}
	msgLine := strings.TrimSpace(strings.SplitN(payload.Commit.Message, "\n", 2)[0])
	res.LatestVersion = shortSHA(remoteSHA)
	res.CommitMessage = msgLine

	if curSHA == "" {
		res.UpdateAvailable = true
		return res, nil
	}
	same := strings.HasPrefix(remoteSHA, curSHA) || strings.HasPrefix(curSHA, remoteSHA)
	res.UpdateAvailable = !same
	return res, nil
}

func guiBuildEnv() []string {
	env := paths.SanitizedChildEnv(os.Environ())
	dataHome := paths.DataHome()
	extraBins := []string{
		wrapper.GetLocalBinDir(),
		filepath.Join(dataHome, "stm-go", "go", "bin"),
		filepath.Join(dataHome, "stm-node", "bin"),
	}
	prefix := strings.Join(extraBins, string(os.PathListSeparator))
	updated := false
	for i, kv := range env {
		if strings.HasPrefix(kv, "PATH=") {
			env[i] = "PATH=" + prefix + string(os.PathListSeparator) + strings.TrimPrefix(kv, "PATH=")
			updated = true
			break
		}
	}
	if !updated {
		env = append(env, "PATH="+prefix)
	}
	return env
}

func runGUIUpdateCmd(ctx context.Context, env []string, dir, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if len(msg) > 400 {
			msg = msg[len(msg)-400:]
		}
		if msg != "" {
			return fmt.Errorf("%s %s failed: %w\n%s", name, strings.Join(args, " "), err, msg)
		}
		return fmt.Errorf("%s %s failed: %w", name, strings.Join(args, " "), err)
	}
	return nil
}

func runGUIUpdate(ctx context.Context, sink progress.Sink) error {
	env := guiBuildEnv()
	srcDir := guiSourceDir()
	binDir := wrapper.GetLocalBinDir()
	if err := os.MkdirAll(filepath.Dir(srcDir), 0755); err != nil {
		return err
	}
	if err := os.MkdirAll(binDir, 0755); err != nil {
		return err
	}

	progress.Step(sink, 1, 5, "Fetching latest changes from GitHub...")
	if _, err := os.Stat(filepath.Join(srcDir, ".git")); err == nil {
		out, stErr := exec.CommandContext(ctx, "git", "-C", srcDir, "status", "--porcelain").Output()
		if stErr == nil && strings.TrimSpace(string(out)) != "" {
			return fmt.Errorf("local source tree %s has uncommitted changes; clean or remove it before updating", srcDir)
		}
		if err := runGUIUpdateCmd(ctx, env, srcDir, "git", "fetch", "origin", guiRepoBranch); err != nil {
			return err
		}
		if err := runGUIUpdateCmd(ctx, env, srcDir, "git", "reset", "--hard", "origin/"+guiRepoBranch); err != nil {
			return err
		}
	} else {
		_ = os.RemoveAll(srcDir)
		if err := runGUIUpdateCmd(ctx, env, filepath.Dir(srcDir), "git", "clone", "--branch", guiRepoBranch, "--depth", "1", guiRepoCloneURL, srcDir); err != nil {
			return err
		}
	}

	revOut, _ := exec.CommandContext(ctx, "git", "-C", srcDir, "rev-parse", "--short", "HEAD").Output()
	newRev := strings.TrimSpace(string(revOut))

	progress.Step(sink, 2, 5, "Building stm-gui web frontend...")
	frontendDir := filepath.Join(srcDir, "cmd/stm-gui/frontend")
	if _, err := exec.LookPath("pnpm"); err == nil {
		if err := runGUIUpdateCmd(ctx, env, frontendDir, "pnpm", "install", "--frozen-lockfile"); err != nil {
			return err
		}
		if err := runGUIUpdateCmd(ctx, env, frontendDir, "pnpm", "run", "build"); err != nil {
			return err
		}
	} else {
		if err := runGUIUpdateCmd(ctx, env, frontendDir, "npm", "install", "--no-audit", "--no-fund"); err != nil {
			return err
		}
		if err := runGUIUpdateCmd(ctx, env, frontendDir, "npm", "run", "build"); err != nil {
			return err
		}
	}

	progress.Step(sink, 3, 5, "Compiling updated stm and stm-gui binaries...")
	guiTags := "desktop,production"
	if exec.Command("pkg-config", "--exists", "webkit2gtk-4.1").Run() == nil {
		guiTags = "desktop,production,webkit2_41"
	}
	tmpCLI := filepath.Join(binDir, fmt.Sprintf("stm.tmp.%d", os.Getpid()))
	tmpGUI := filepath.Join(binDir, fmt.Sprintf("stm-gui.tmp.%d", os.Getpid()))
	defer func() {
		_ = os.Remove(tmpCLI)
		_ = os.Remove(tmpGUI)
	}()

	if err := runGUIUpdateCmd(ctx, env, srcDir, "go", "build", "-o", tmpCLI, "./cmd/stm"); err != nil {
		return err
	}
	ldflags := fmt.Sprintf("-X main.BuildCommit=%s", newRev)
	if err := runGUIUpdateCmd(ctx, env, srcDir, "go", "build", "-tags", guiTags, "-ldflags", ldflags, "-o", tmpGUI, "./cmd/stm-gui"); err != nil {
		return err
	}
	if err := os.Chmod(tmpCLI, 0755); err != nil {
		return err
	}
	if err := os.Chmod(tmpGUI, 0755); err != nil {
		return err
	}
	if err := os.Rename(tmpCLI, filepath.Join(binDir, "stm")); err != nil {
		return err
	}
	if err := os.Rename(tmpGUI, filepath.Join(binDir, "stm-gui")); err != nil {
		return err
	}

	progress.Step(sink, 4, 5, "Updating desktop entry and application icons...")
	dataHome := paths.DataHome()
	if dataHome != "" {
		installIconFile(filepath.Join(srcDir, "cmd/stm-gui/assets/icon.svg"), filepath.Join(dataHome, "icons/hicolor/scalable/apps/stm-gui.svg"))
		installIconFile(filepath.Join(srcDir, "cmd/stm-gui/assets/icon.png"), filepath.Join(dataHome, "icons/hicolor/256x256/apps/stm-gui.png"))
	}
	_ = wrapper.DeployGUIDesktopEntry(filepath.Join(binDir, "stm-gui"))

	progress.Step(sink, 5, 5, "Verifying environment hooks...")
	if err := install.FixEnvironmentWithProgress(sink); err != nil {
		progress.Warn(sink, fmt.Sprintf("Environment check note: %v", err))
	}
	if newRev != "" {
		BuildCommit = newRev
	}
	progress.Pass(sink, fmt.Sprintf("Updated stm-gui to %s", formatVersionWithCommit(Version, newRev)))
	return nil
}

func installIconFile(src, dst string) {
	data, err := os.ReadFile(src)
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return
	}
	_ = os.WriteFile(dst, data, 0644)
}
