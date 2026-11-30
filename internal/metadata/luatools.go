package metadata

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"stm/internal/config"
	"stm/internal/luafile"
	"stm/internal/paths"
)

const (
	luaToolsBaseURL    = "https://lua.tools"
	luaToolsAuthURL    = "https://db.lua.tools/auth/v1/token?grant_type=refresh_token"
	luaToolsAnonKey    = "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJpYXQiOjE3NzYwMzkzNzYsImV4cCI6MTg5MzQ1NjAwMCwicm9sZSI6ImFub24iLCJpc3MiOiJzdXBhYmFzZSJ9.f_-K38u3odjltP-g_67FVmG32Vg-_-k-lNBvIaVUVBM"
	luaToolsAuthSource = "Luie"
	luaToolsCacheTTL   = 24 * time.Hour
)

// LuaToolsManifest is metadata translated from a lua.tools unlock script into
// native AceSLS configuration sections.
type LuaToolsManifest struct {
	AppID         int
	AppKey        string
	DepotKeys     map[int]string
	ManifestIDs   map[int]string
	AppTokens     map[int]string
	ExtraAppIDs   []int
	ExtraAppNames map[int]string
	Stale         bool
	Warning       string
}

var (
	luaToolsHTTPClient = &http.Client{Timeout: 30 * time.Second}
	luaToolsSleep      = time.Sleep

	luatoolsAppRe      = regexp.MustCompile(`addappid\s*\(\s*(\d+)(?:\s*,\s*(\d+))?(?:\s*,\s*["']([^"']+)["'])?\s*\)`)
	luatoolsManifestRe = regexp.MustCompile(`setManifestid\s*\(\s*(\d+)\s*,\s*["'](\d+)["']`)
	luatoolsTokenRe    = regexp.MustCompile(`addtoken\s*\(\s*(\d+)\s*,\s*["']?([^"'\s,\)]+)["']?\s*\)`)
	luatoolsKeyRe      = regexp.MustCompile(`(?i)^[a-f0-9]{64}$`)
)

// LuaToolsSession is a Supabase session used for lua.tools metadata requests.
type LuaToolsSession struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int64  `json:"expires_in"`
	ExpiresAt    int64  `json:"expires_at"`
}

// LuaToolsSessionAvailable reports whether a token or refresh session can be used.
func LuaToolsSessionAvailable() bool {
	if strings.TrimSpace(os.Getenv("LUATOOLS_TOKEN")) != "" {
		return true
	}
	token, refresh, _ := config.GetLuaToolsSession()
	if token != "" || refresh != "" {
		return true
	}
	_, err := os.Stat(luaToolsSessionPath())
	return err == nil
}

// FetchLuaToolsManifest downloads and parses lua.tools metadata for an AppID.
func FetchLuaToolsManifest(appID int) (*LuaToolsManifest, error) {
	return fetchLuaToolsManifest(appID, false)
}

// FetchLuaToolsManifestIgnoringBudget refreshes lua.tools metadata without consuming the local daily budget.
func FetchLuaToolsManifestIgnoringBudget(appID int) (*LuaToolsManifest, error) {
	return fetchLuaToolsManifest(appID, true)
}

func fetchLuaToolsManifest(appID int, ignoreBudget bool) (*LuaToolsManifest, error) {
	if appID <= 0 {
		return nil, fmt.Errorf("invalid app ID: %d", appID)
	}
	if data, ok := cachedLuaToolsManifest(appID); ok {
		return parseLuaToolsManifest(appID, string(data)), nil
	}

	staleData, staleAt, hasStale := readLuaToolsManifestCache(appID)
	useStale := func(reason string) (*LuaToolsManifest, error) {
		if !hasStale {
			return nil, fmt.Errorf("%s", reason)
		}
		manifest := parseLuaToolsManifest(appID, string(staleData))
		manifest.Stale = true
		manifest.Warning = fmt.Sprintf("%s; using stale lua.tools cache from %s", reason, formatCacheAge(staleAt))
		return manifest, nil
	}

	token, tokenErr := luaToolsToken()
	var lastErr error
	if tokenErr != nil {
		lastErr = fmt.Errorf("lua.tools session unavailable: %w", tokenErr)
	} else {
		endpoint := luaToolsBaseURL + "/api/manifest/download?" + url.Values{
			"appid":  {strconv.Itoa(appID)},
			"source": {luaToolsAuthSource},
		}.Encode()

		for attempt := 0; attempt < 3; attempt++ {
			if attempt > 0 {
				luaToolsSleep(time.Duration(attempt) * time.Second)
			}
			if !ignoreBudget && !allowRefresh(providerLuaTools) {
				lastErr = fmt.Errorf("lua.tools refresh budget exhausted for today")
				break
			}

			req, err := http.NewRequest(http.MethodGet, endpoint, nil)
			if err != nil {
				return useStale(err.Error())
			}
			req.Header.Set("Authorization", "Bearer "+token)

			resp, err := luaToolsHTTPClient.Do(req)
			if err != nil {
				lastErr = fmt.Errorf("lua.tools request failed: %w", err)
				continue
			}
			status := resp.StatusCode
			data, readErr := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
			_ = resp.Body.Close()
			if status >= 200 && status < 300 && readErr == nil {
				saveManifestCache(appID, data)
				return parseLuaToolsManifest(appID, string(data)), nil
			}
			if readErr != nil {
				lastErr = fmt.Errorf("reading lua.tools response: %w", readErr)
			} else {
				lastErr = fmt.Errorf("lua.tools returned status %d", status)
			}
			if status != http.StatusTooManyRequests {
				break
			}
		}
	}

	if data, err := fetchCommunityManifest(appID); err == nil {
		saveManifestCache(appID, data)
		return parseLuaToolsManifest(appID, string(data)), nil
	}

	if lastErr == nil {
		lastErr = fmt.Errorf("lua.tools metadata unavailable")
	}
	return useStale(fmt.Sprintf("manifest metadata unavailable: %v; community mirror fallback failed", lastErr))
}

func parseLuaToolsManifest(appID int, content string) *LuaToolsManifest {
	result := &LuaToolsManifest{
		AppID:         appID,
		DepotKeys:     make(map[int]string),
		ManifestIDs:   make(map[int]string),
		AppTokens:     make(map[int]string),
		ExtraAppNames: luafile.CommentAppNames(content),
	}
	seenExtra := make(map[int]bool)

	for _, line := range strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "--") {
			continue
		}

		for _, match := range luatoolsAppRe.FindAllStringSubmatch(trimmed, -1) {
			id, err := strconv.Atoi(match[1])
			if err != nil || id <= 0 {
				continue
			}
			key := strings.TrimSpace(match[3])
			if match[3] != "" {
				if !luatoolsKeyRe.MatchString(key) {
					continue
				}
				result.DepotKeys[id] = strings.ToLower(key)
				if id == appID {
					result.AppKey = strings.ToLower(key)
				}
				continue
			}
			if !seenExtra[id] {
				seenExtra[id] = true
				result.ExtraAppIDs = append(result.ExtraAppIDs, id)
			}
		}

		for _, match := range luatoolsManifestRe.FindAllStringSubmatch(trimmed, -1) {
			id, err := strconv.Atoi(match[1])
			if err != nil || id <= 0 || match[2] == "" {
				continue
			}
			result.ManifestIDs[id] = match[2]
		}

		for _, match := range luatoolsTokenRe.FindAllStringSubmatch(trimmed, -1) {
			id, err := strconv.Atoi(match[1])
			if err != nil || id <= 0 || match[2] == "" {
				continue
			}
			result.AppTokens[id] = match[2]
		}
	}

	return result
}

func luaToolsToken() (string, error) {
	if token := strings.TrimSpace(os.Getenv("LUATOOLS_TOKEN")); token != "" {
		return token, nil
	}

	token, refresh, expiresAt := config.GetLuaToolsSession()
	if sessionUsable(token, expiresAt) {
		return token, nil
	}

	if refresh == "" {
		session, err := readLumenSession()
		if err != nil {
			return "", fmt.Errorf("no lua.tools session available: %w", err)
		}
		if sessionUsable(session.AccessToken, session.ExpiresAt) {
			if err := config.SetLuaToolsSession(session.AccessToken, session.RefreshToken, session.ExpiresAt); err != nil {
				return "", fmt.Errorf("saving lua.tools session: %w", err)
			}
			return session.AccessToken, nil
		}
		refresh = session.RefreshToken
	}
	if refresh == "" {
		return "", fmt.Errorf("lua.tools session expired and no refresh token is available")
	}

	refreshed, err := refreshLuaToolsSession(refresh)
	if err != nil {
		return "", err
	}
	if err := config.SetLuaToolsSession(refreshed.AccessToken, refreshed.RefreshToken, refreshed.ExpiresAt); err != nil {
		return "", fmt.Errorf("saving refreshed lua.tools session: %w", err)
	}
	return refreshed.AccessToken, nil
}

func sessionUsable(token string, expiresAt int64) bool {
	if token == "" {
		return false
	}
	if expiresAt <= 0 {
		return true
	}
	return expiresAt > time.Now().Add(2*time.Minute).Unix()
}

func luaToolsSessionPath() string {
	return filepath.Join(paths.DataHome(), "Lumen", "luatools", "backend", "data", "lua_tools_auth.json")
}

func manifestCachePath(appID int) string {
	return filepath.Join(cacheRoot(), "luatools", strconv.Itoa(appID)+".lua")
}

func saveManifestCache(appID int, data []byte) {
	path := manifestCachePath(appID)
	_ = os.MkdirAll(filepath.Dir(path), 0755)
	_ = os.WriteFile(path, data, 0644)
}

func readLuaToolsManifestCache(appID int) ([]byte, time.Time, bool) {
	if os.Getenv("STM_LUATOOLS_NO_CACHE") != "" {
		return nil, time.Time{}, false
	}
	path := manifestCachePath(appID)
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || info.Size() == 0 {
		return nil, time.Time{}, false
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 {
		return nil, time.Time{}, false
	}
	return data, info.ModTime(), true
}

func cachedLuaToolsManifest(appID int) ([]byte, bool) {
	data, fetchedAt, ok := readLuaToolsManifestCache(appID)
	if !ok {
		return nil, false
	}
	age := time.Since(fetchedAt)
	if age < 0 || age >= luaToolsCacheTTL {
		return nil, false
	}
	return data, true
}

func fetchCommunityManifest(appID int) ([]byte, error) {
	endpoint := fmt.Sprintf("https://maniluahub.com/api/files/%d/lua", appID)
	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}

	client := *luaToolsHTTPClient
	client.Timeout = 5 * time.Second
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("community manifest request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		return nil, fmt.Errorf("community mirror returned status %d", resp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, fmt.Errorf("reading community manifest: %w", err)
	}
	if !bytes.Contains(data, []byte("addappid(")) {
		return nil, fmt.Errorf("community mirror returned an unexpected response")
	}
	return data, nil
}

func readLumenSession() (*LuaToolsSession, error) {
	data, err := os.ReadFile(luaToolsSessionPath())
	if err != nil {
		return nil, err
	}
	var session LuaToolsSession
	if err := json.Unmarshal(data, &session); err != nil {
		return nil, fmt.Errorf("parsing Lumen lua.tools session: %w", err)
	}
	if session.AccessToken == "" && session.RefreshToken == "" {
		return nil, fmt.Errorf("Lumen lua.tools session is empty")
	}
	return &session, nil
}

func refreshLuaToolsSession(refresh string) (*LuaToolsSession, error) {
	body, err := json.Marshal(map[string]string{"refresh_token": refresh})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequest(http.MethodPost, luaToolsAuthURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("apikey", luaToolsAnonKey)

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("lua.tools token refresh failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("lua.tools token refresh returned status %d: %s", resp.StatusCode, strings.TrimSpace(string(data)))
	}

	var session LuaToolsSession
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&session); err != nil {
		return nil, fmt.Errorf("parsing lua.tools token refresh response: %w", err)
	}
	if session.AccessToken == "" {
		return nil, fmt.Errorf("lua.tools token refresh returned no access token")
	}
	if session.RefreshToken == "" {
		session.RefreshToken = refresh
	}
	if session.ExpiresAt <= 0 {
		session.ExpiresAt = time.Now().Add(time.Duration(session.ExpiresIn) * time.Second).Unix()
	}
	return &session, nil
}
