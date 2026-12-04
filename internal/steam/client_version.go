package steam

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var steamClientVersionRe = regexp.MustCompile(`"version"\s+"([^"]+)"`)

// ClientVersion describes the installed Steam client build.
type ClientVersion struct {
	Version  string
	Channel  string
	Manifest string
}

// FindClientVersion reads the installed Steam client version from the package
// manifests. It checks the native stable/beta manifests first and then the
// Steam Deck variants.
func FindClientVersion(steamDir string) (ClientVersion, error) {
	if strings.TrimSpace(steamDir) == "" {
		return ClientVersion{}, fmt.Errorf("steam directory is empty")
	}
	candidates := []struct {
		channel  string
		manifest string
	}{
		{"stable", "steam_client_steamrt64.manifest"},
		{"beta", "steam_client_publicbeta_steamrt64.manifest"},
		{"steamdeck-stable", "steam_client_steamdeck_stable_steamrt64.manifest"},
		{"steamdeck-beta", "steam_client_steamdeck_publicbeta_steamrt64.manifest"},
	}
	for _, candidate := range candidates {
		path := filepath.Join(steamDir, "package", candidate.manifest)
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		match := steamClientVersionRe.FindSubmatch(data)
		if len(match) < 2 || strings.TrimSpace(string(match[1])) == "" {
			continue
		}
		return ClientVersion{
			Version:  strings.TrimSpace(string(match[1])),
			Channel:  candidate.channel,
			Manifest: path,
		}, nil
	}
	return ClientVersion{}, fmt.Errorf("Steam client version manifest not found under %s/package", steamDir)
}
