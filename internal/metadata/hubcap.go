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
	Stale         bool
	Warning       string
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

func readHubcapCache(appID int, key string) (*HubcapPackage, bool, time.Time) {
	if os.Getenv("STM_HUBCAP_NO_CACHE") != "" {
		return nil, false, time.Time{}
	}
	data, err := os.ReadFile(hubcapCachePath(appID, key))
	if err != nil {
		return nil, false, time.Time{}
	}
	var entry hubcapCacheEntry
	if err := json.Unmarshal(data, &entry); err != nil {
		return nil, false, time.Time{}
	}
	if entry.KeyHash != hubcapKeyHash(key) {
		return nil, false, time.Time{}
	}
	fetchedAt := time.Unix(entry.FetchedAt, 0)
	age := time.Since(fetchedAt)
	fresh := age >= 0 && age <= hubcapCacheTTL
	if !entry.HasManifest {
		return newHubcapPackage(appID), fresh, fetchedAt
	}
	pkg, err := hubcapPackageFromArchive(appID, entry.Archive)
	if err != nil {
		return nil, false, time.Time{}
	}
	return pkg, fresh, fetchedAt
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
	return fetchHubcapPackage(appID, apiKey, false)
}

// FetchHubcapPackageIgnoringBudget refreshes Hubcap metadata without consuming the local daily budget.
func FetchHubcapPackageIgnoringBudget(appID int, apiKey string) (*HubcapPackage, error) {
	return fetchHubcapPackage(appID, apiKey, true)
}

func fetchHubcapPackage(appID int, apiKey string, ignoreBudget bool) (*HubcapPackage, error) {
	key := strings.TrimSpace(apiKey)
	if appID <= 0 {
		return nil, fmt.Errorf("invalid app ID: %d", appID)
	}
	if key == "" {
		return nil, fmt.Errorf("missing Hubcap API key")
	}
	cachedPkg, fresh, fetchedAt := readHubcapCache(appID, key)
	if fresh {
		return cachedPkg, nil
	}
	useStale := func(reason string) (*HubcapPackage, error) {
		if cachedPkg == nil {
			return nil, fmt.Errorf("%s", reason)
		}
		cachedPkg.Stale = true
		cachedPkg.Warning = fmt.Sprintf("%s; using stale Hubcap cache from %s", reason, formatCacheAge(fetchedAt))
		return cachedPkg, nil
	}

	if !ignoreBudget && !allowRefresh(providerHubcap) {
		return useStale("Hubcap refresh budget exhausted for today")
	}

	statusURL := fmt.Sprintf("%s/status/%d", HubcapBaseURL, appID)
	resp, err := hubcapGet(statusURL, key)
	if err != nil {
		return useStale(err.Error())
	}
	body, err := readHubcapBody(resp, 1<<20)
	if err != nil {
		return useStale(err.Error())
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return useStale("invalid or unauthorized Hubcap API key")
	}
	if resp.StatusCode == http.StatusNotFound {
		return useStale(fmt.Sprintf("game %d not found on Hubcap", appID))
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return useStale("Hubcap API daily limit reached")
	}
	if resp.StatusCode != http.StatusOK {
		return useStale(fmt.Sprintf("hubcap status returned HTTP %d", resp.StatusCode))
	}

	var status hubcapStatusResponse
	if err := json.Unmarshal(body, &status); err != nil {
		return useStale(fmt.Sprintf("failed parsing Hubcap status: %v", err))
	}
	if !status.ManifestFileExists {
		saveHubcapCache(appID, key, false, nil)
		return newHubcapPackage(appID), nil
	}

	manifestURL := fmt.Sprintf("%s/manifest/%d", HubcapBaseURL, appID)
	resp, err = hubcapGet(manifestURL, key)
	if err != nil {
		return useStale(err.Error())
	}
	archive, err := readHubcapBody(resp, 64<<20)
	if err != nil {
		return useStale(err.Error())
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return useStale("invalid or unauthorized Hubcap API key")
	}
	if resp.StatusCode == http.StatusNotFound {
		return useStale(fmt.Sprintf("no Hubcap manifest for app %d", appID))
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return useStale("Hubcap API daily limit reached")
	}
	if resp.StatusCode != http.StatusOK {
		return useStale(fmt.Sprintf("Hubcap manifest download returned HTTP %d", resp.StatusCode))
	}

	pkg, err := hubcapPackageFromArchive(appID, archive)
	if err != nil {
		return useStale(err.Error())
	}
	saveHubcapCache(appID, key, true, archive)
	InvalidateHubcapAccountStatsCache()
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
