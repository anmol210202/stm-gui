package steamcmd

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"stm/internal/paths"
)

const (
	archiveURL       = "https://steamcdn-a.akamaihd.net/client/installer/steamcmd_linux.tar.gz"
	archiveFallback  = "https://media.steampowered.com/client/installer/steamcmd_linux.tar.gz"
	maxArchiveSize   = 64 << 20
	maxOutputSize    = 8 << 20
	defaultInfoLimit = 5 * time.Minute
)

var downloadURLs = []string{archiveURL, archiveFallback}

var httpClient = &http.Client{Timeout: 45 * time.Second}

var (
	ensureMu sync.Mutex
	infoMu   sync.Mutex
)

// InstallDir is the managed portable SteamCMD location.
func InstallDir() string {
	return filepath.Join(paths.DataHome(), "stm", "steamcmd")
}

// BootstrapPath is the managed steamcmd.sh launcher.
func BootstrapPath() string {
	return filepath.Join(InstallDir(), "steamcmd.sh")
}

// Installed reports whether the managed SteamCMD archive has been extracted.
func Installed() bool {
	if !regularExecutable(BootstrapPath()) {
		return false
	}
	return regularExecutable(filepath.Join(InstallDir(), "linux32", "steamcmd"))
}

func regularExecutable(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Mode()&0111 != 0
}

// Path returns the managed launcher, STEAMCMD_PATH, or a system steamcmd.
func Path() (string, error) {
	if Installed() {
		return BootstrapPath(), nil
	}
	if configured := strings.TrimSpace(os.Getenv("STEAMCMD_PATH")); configured != "" {
		if info, err := os.Stat(configured); err == nil && !info.IsDir() {
			return configured, nil
		}
	}
	if found, err := exec.LookPath("steamcmd"); err == nil {
		return found, nil
	}
	return "", fmt.Errorf("steamcmd not found; run 'stm system install' or set STEAMCMD_PATH")
}

// EnsureInstalled downloads and extracts the managed portable SteamCMD archive.
func EnsureInstalled() error {
	ensureMu.Lock()
	defer ensureMu.Unlock()
	if Installed() {
		return nil
	}

	parent := filepath.Dir(InstallDir())
	if err := os.MkdirAll(parent, 0755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(parent, "steamcmd-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	archive := filepath.Join(tmp, "steamcmd_linux.tar.gz")
	if err := downloadArchive(archive); err != nil {
		return err
	}

	root := filepath.Join(tmp, "root")
	if err := os.MkdirAll(root, 0755); err != nil {
		return err
	}
	if err := extractTarGz(archive, root); err != nil {
		return err
	}
	for _, name := range []string{"steamcmd.sh", filepath.Join("linux32", "steamcmd")} {
		if err := os.Chmod(filepath.Join(root, name), 0755); err != nil {
			return err
		}
	}
	if !regularExecutable(filepath.Join(root, "steamcmd.sh")) ||
		!regularExecutable(filepath.Join(root, "linux32", "steamcmd")) {
		return fmt.Errorf("steamcmd archive did not contain the expected launcher")
	}

	if err := os.RemoveAll(InstallDir()); err != nil {
		return err
	}
	if err := os.Rename(root, InstallDir()); err != nil {
		return err
	}
	return nil
}

func downloadArchive(dest string) error {
	var lastErr error
	for _, endpoint := range downloadURLs {
		if err := downloadOne(endpoint, dest); err == nil {
			return nil
		} else {
			lastErr = err
		}
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no download endpoint configured")
	}
	return fmt.Errorf("steamcmd download failed: %w", lastErr)
}

func downloadOne(endpoint, dest string) error {
	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s returned status %d", endpoint, resp.StatusCode)
	}
	file, err := os.Create(dest)
	if err != nil {
		return err
	}
	defer file.Close()
	if _, err := io.Copy(file, io.LimitReader(resp.Body, maxArchiveSize)); err != nil {
		return err
	}
	return file.Sync()
}

func extractTarGz(archivePath, dest string) error {
	file, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer file.Close()
	gz, err := gzip.NewReader(file)
	if err != nil {
		return err
	}
	defer gz.Close()

	reader := tar.NewReader(gz)
	for {
		header, err := reader.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		name := filepath.Clean(header.Name)
		if name == "." || strings.HasPrefix(name, "..") || filepath.IsAbs(name) {
			return fmt.Errorf("unsafe steamcmd archive path %q", header.Name)
		}
		target := filepath.Join(dest, name)
		if rel, err := filepath.Rel(dest, target); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return fmt.Errorf("unsafe steamcmd archive path %q", header.Name)
		}

		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
				return err
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, os.FileMode(header.Mode)&0777)
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, io.LimitReader(reader, maxArchiveSize)); err != nil {
				_ = out.Close()
				return err
			}
			if err := out.Close(); err != nil {
				return err
			}
		default:
			// SteamCMD archives contain only files and directories.
			continue
		}
	}
}

// Info runs app_info_print for an AppID and returns the raw console output.
func Info(appID int) ([]byte, error) {
	if appID <= 0 {
		return nil, fmt.Errorf("invalid app ID: %d", appID)
	}
	infoMu.Lock()
	defer infoMu.Unlock()
	path, err := Path()
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), defaultInfoLimit)
	defer cancel()
	cmd := exec.CommandContext(ctx, path,
		"+login", "anonymous",
		"+app_info_update", "1",
		"+app_info_print", fmt.Sprint(appID),
		"+quit",
	)
	cmd.Env = paths.SanitizedChildEnv(os.Environ())
	if filepath.Base(path) == "steamcmd.sh" {
		cmd.Dir = filepath.Dir(path)
	} else {
		cmd.Dir = os.TempDir()
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	cmd.WaitDelay = 5 * time.Second

	var stdout, stderr limitedBuffer
	stdout.limit = maxOutputSize
	stderr.limit = maxOutputSize
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		tail := strings.TrimSpace(stderr.String())
		if tail == "" {
			tail = strings.TrimSpace(stdout.String())
		}
		if tail != "" {
			return nil, fmt.Errorf("steamcmd failed: %w: %s", err, tail)
		}
		return nil, fmt.Errorf("steamcmd failed: %w", err)
	}
	if stdout.Len() == 0 {
		return nil, fmt.Errorf("steamcmd returned no app info")
	}
	return stdout.Bytes(), nil
}

type limitedBuffer struct {
	bytes.Buffer
	limit int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	remaining := b.limit - b.Len()
	if remaining <= 0 {
		return len(p), nil
	}
	if len(p) > remaining {
		p = p[:remaining]
	}
	return b.Buffer.Write(p)
}
