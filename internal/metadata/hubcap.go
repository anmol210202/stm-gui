package metadata

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// HubcapBaseURL is the official HubcapDB API endpoint.
var HubcapBaseURL = "https://hubcapmanifest.com/api/v1"

type hubcapStatusResponse struct {
	Status             string `json:"status"`
	ManifestFileExists bool   `json:"manifest_file_exists"`
}

// HubcapPackage contains depot metadata extracted from a Hubcap manifest archive.
type HubcapPackage struct {
	AppID         int
	DepotKeys     map[int]string
	ManifestIDs   map[int]string
	ManifestFiles map[int][]byte
}

var hubcapManifestFileRe = regexp.MustCompile(`^(\d+)_(\d+)\.manifest$`)

const hubcapCacheTTL = 24 * time.Hour

type hubcapCacheEntry struct {
	FetchedAt   int64  `json:"fetched_at"`
	KeyHash     string `json:"key_hash"`
	HasManifest bool   `json:"has_manifest"`
	Archive     []byte `json:"archive,omitempty"`
}

func newHubcapPackage(appID int) *HubcapPackage {
	return &HubcapPackage{
		AppID:         appID,
		DepotKeys:     make(map[int]string),
		ManifestIDs:   make(map[int]string),
		ManifestFiles: make(map[int][]byte),
	}
}

func hubcapKeyHash(key string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(key)))
	return hex.EncodeToString(sum[:8])
}

func hubcapCachePath(appID int, key string) string {
	return filepath.Join(cacheRoot(), "hubcap", fmt.Sprintf("%d-%s.json", appID, hubcapKeyHash(key)))
}

func loadHubcapCache(appID int, key string) (*HubcapPackage, bool) {
	if os.Getenv("STM_HUBCAP_NO_CACHE") != "" {
		return nil, false
	}
	data, err := os.ReadFile(hubcapCachePath(appID, key))
	if err != nil {
		return nil, false
	}
	var entry hubcapCacheEntry
	if err := json.Unmarshal(data, &entry); err != nil {
		return nil, false
	}
	if entry.KeyHash != hubcapKeyHash(key) {
		return nil, false
	}
	age := time.Since(time.Unix(entry.FetchedAt, 0))
	if age < 0 || age > hubcapCacheTTL {
		return nil, false
	}
	if !entry.HasManifest {
		return newHubcapPackage(appID), true
	}
	pkg, err := hubcapPackageFromArchive(appID, entry.Archive)
	if err != nil {
		return nil, false
	}
	return pkg, true
}

func saveHubcapCache(appID int, key string, hasManifest bool, archive []byte) {
	entry := hubcapCacheEntry{
		FetchedAt:   time.Now().Unix(),
		KeyHash:     hubcapKeyHash(key),
		HasManifest: hasManifest,
		Archive:     archive,
	}
	data, err := json.Marshal(entry)
	if err != nil {
		return
	}
	path := hubcapCachePath(appID, key)
	_ = os.MkdirAll(filepath.Dir(path), 0755)
	_ = os.WriteFile(path, data, 0600)
}

func hubcapPackageFromArchive(appID int, archive []byte) (*HubcapPackage, error) {
	zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return nil, fmt.Errorf("failed reading Hubcap manifest archive: %w", err)
	}
	return parseHubcapArchive(appID, zr)
}

// FetchHubcapPackage loads depot keys, manifest IDs, and manifest files from HubcapDB.
func FetchHubcapPackage(appID int, apiKey string) (*HubcapPackage, error) {
	key := strings.TrimSpace(apiKey)
	if appID <= 0 {
		return nil, fmt.Errorf("invalid app ID: %d", appID)
	}
	if key == "" {
		return nil, fmt.Errorf("missing Hubcap API key")
	}
	if pkg, ok := loadHubcapCache(appID, key); ok {
		return pkg, nil
	}

	statusURL := fmt.Sprintf("%s/status/%d", HubcapBaseURL, appID)
	resp, err := hubcapGet(statusURL, key)
	if err != nil {
		return nil, err
	}
	body, err := readHubcapBody(resp, 1<<20)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, fmt.Errorf("invalid or unauthorized Hubcap API key")
	}
	if resp.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("game %d not found on Hubcap", appID)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("hubcap status returned HTTP %d", resp.StatusCode)
	}

	var status hubcapStatusResponse
	if err := json.Unmarshal(body, &status); err != nil {
		return nil, fmt.Errorf("failed parsing Hubcap status: %w", err)
	}
	if !status.ManifestFileExists {
		saveHubcapCache(appID, key, false, nil)
		return newHubcapPackage(appID), nil
	}

	manifestURL := fmt.Sprintf("%s/manifest/%d", HubcapBaseURL, appID)
	resp, err = hubcapGet(manifestURL, key)
	if err != nil {
		return nil, err
	}
	archive, err := readHubcapBody(resp, 64<<20)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, fmt.Errorf("invalid or unauthorized Hubcap API key")
	}
	if resp.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("no Hubcap manifest for app %d", appID)
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, fmt.Errorf("Hubcap API daily limit reached")
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Hubcap manifest download returned HTTP %d", resp.StatusCode)
	}

	pkg, err := hubcapPackageFromArchive(appID, archive)
	if err != nil {
		return nil, err
	}
	saveHubcapCache(appID, key, true, archive)
	return pkg, nil
}

func hubcapGet(endpoint, key string) (*http.Response, error) {
	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("User-Agent", "stm/3.0.3 (Linux; x86_64)")

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("hubcap request failed: %s", strings.ReplaceAll(err.Error(), key, "<redacted>"))
	}
	return resp, nil
}

func readHubcapBody(resp *http.Response, limit int64) ([]byte, error) {
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil {
		return nil, fmt.Errorf("failed reading Hubcap response: %w", err)
	}
	return data, nil
}

func parseHubcapArchive(appID int, zr *zip.Reader) (*HubcapPackage, error) {
	pkg := newHubcapPackage(appID)

	var luaFile *zip.File
	preferredName := strconv.Itoa(appID) + ".lua"
	for _, entry := range zr.File {
		name := path.Base(entry.Name)
		if strings.EqualFold(name, preferredName) {
			luaFile = entry
			break
		}
		if luaFile == nil && strings.HasSuffix(strings.ToLower(name), ".lua") {
			luaFile = entry
		}
	}
	if luaFile == nil {
		return nil, fmt.Errorf("Hubcap archive contains no Lua metadata")
	}

	luaData, err := readZipEntry(luaFile, 4<<20)
	if err != nil {
		return nil, err
	}
	parsed := parseLuaToolsManifest(appID, string(luaData))
	pkg.DepotKeys = parsed.DepotKeys
	pkg.ManifestIDs = parsed.ManifestIDs

	for _, entry := range zr.File {
		match := hubcapManifestFileRe.FindStringSubmatch(path.Base(entry.Name))
		if len(match) != 3 {
			continue
		}
		depotID, err := strconv.Atoi(match[1])
		if err != nil || pkg.ManifestIDs[depotID] != match[2] {
			continue
		}
		data, err := readZipEntry(entry, 16<<20)
		if err != nil {
			return nil, err
		}
		pkg.ManifestFiles[depotID] = data
	}

	return pkg, nil
}

func readZipEntry(entry *zip.File, limit int64) ([]byte, error) {
	rc, err := entry.Open()
	if err != nil {
		return nil, fmt.Errorf("failed opening %s: %w", entry.Name, err)
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, limit))
	if err != nil {
		return nil, fmt.Errorf("failed reading %s: %w", entry.Name, err)
	}
	return data, nil
}
