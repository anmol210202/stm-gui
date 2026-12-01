package metadata

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// GameInfo represents metadata for a Steam game or application.
type GameInfo struct {
	AppID            int            `json:"appid"`
	Name             string         `json:"name"`
	Type             string         `json:"type"`
	ShortDescription string         `json:"short_description"`
	HeaderImage      string         `json:"header_image"`
	ReleaseDate      string         `json:"release_date"`
	Developers       []string       `json:"developers"`
	Publishers       []string       `json:"publishers"`
	DLCAppIDs        []int          `json:"dlc_appids"`
	DLCNames         map[int]string `json:"dlc_names"`
}

// SearchItem represents a brief search hit from the Steam Store search API.
type SearchItem struct {
	AppID int    `json:"id"`
	Name  string `json:"name"`
	Type  string `json:"type,omitempty"`
	Price string `json:"price,omitempty"`
}

// PackageApp is an app included in a Steam package/sub.
type PackageApp struct {
	AppID int
	Name  string
}

// PackageInfo describes a Steam package/sub and its included apps.
type PackageInfo struct {
	PackageID int
	Name      string
	Apps      []PackageApp
}

var (
	dialer = &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
	}

	transport = &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			// Prefer tcp4 when system IPv6 route is unreachable
			conn, err := dialer.DialContext(ctx, "tcp4", addr)
			if err == nil {
				return conn, nil
			}
			return dialer.DialContext(ctx, network, addr)
		},
		ForceAttemptHTTP2:   true,
		MaxIdleConns:        100,
		IdleConnTimeout:     90 * time.Second,
		TLSHandshakeTimeout: 10 * time.Second,
	}

	httpClient = &http.Client{
		Transport: transport,
		Timeout:   15 * time.Second,
	}
)

// SetHTTPClient overrides the HTTP client for testing.
func SetHTTPClient(client *http.Client) {
	httpClient = client
}

// SearchStore queries the Steam store search API for games matching the query.
func SearchStore(query string) ([]SearchItem, error) {
	if query == "" {
		return nil, nil
	}

	endpoint := fmt.Sprintf("https://store.steampowered.com/api/storesearch/?term=%s&l=english&cc=US", url.QueryEscape(query))
	resp, err := httpClient.Get(endpoint)
	if err != nil {
		return nil, fmt.Errorf("search request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("steam search returned status: %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed reading search response: %w", err)
	}

	var searchResp struct {
		Total int `json:"total"`
		Items []struct {
			ID    int    `json:"id"`
			Name  string `json:"name"`
			Type  string `json:"type"`
			Price *struct {
				FinalFormatted string `json:"final_formatted"`
			} `json:"price"`
		} `json:"items"`
	}

	if err := json.Unmarshal(body, &searchResp); err != nil {
		return nil, fmt.Errorf("failed parsing search JSON: %w", err)
	}

	var results []SearchItem
	for _, item := range searchResp.Items {
		priceStr := ""
		if item.Price != nil {
			priceStr = item.Price.FinalFormatted
		}
		results = append(results, SearchItem{
			AppID: item.ID,
			Name:  item.Name,
			Type:  item.Type,
			Price: priceStr,
		})
	}

	return results, nil
}

// ResolveStoreApp looks up a numeric store ID as an app, then as a package/sub.
func ResolveStoreApp(id int) (*SearchItem, error) {
	if id <= 0 {
		return nil, fmt.Errorf("invalid store id: %d", id)
	}
	info, appErr := FetchAppDetails(id)
	if appErr == nil && info != nil {
		return &SearchItem{AppID: info.AppID, Name: info.Name, Type: "app"}, nil
	}
	pkg, pkgErr := FetchPackageDetails(id)
	if pkgErr == nil && pkg != nil {
		return &SearchItem{AppID: pkg.PackageID, Name: pkg.Name, Type: "sub"}, nil
	}
	if appErr != nil {
		return nil, appErr
	}
	return nil, pkgErr
}

// FetchPackageDetails queries Steam's packagedetails API for the apps in a package.
func FetchPackageDetails(packageID int) (*PackageInfo, error) {
	if packageID <= 0 {
		return nil, fmt.Errorf("invalid package ID: %d", packageID)
	}
	endpoint := fmt.Sprintf("https://store.steampowered.com/api/packagedetails?packageids=%d&l=english", packageID)
	resp, err := httpClient.Get(endpoint)
	if err != nil {
		return nil, fmt.Errorf("package details request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("steam packagedetails returned status: %d", resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed reading packagedetails response: %w", err)
	}

	var raw map[string]struct {
		Success bool `json:"success"`
		Data    struct {
			Name string `json:"name"`
			Apps []struct {
				ID   int    `json:"id"`
				Name string `json:"name"`
			} `json:"apps"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("failed parsing packagedetails JSON: %w", err)
	}
	entry, ok := raw[strconv.Itoa(packageID)]
	if !ok || !entry.Success {
		return nil, fmt.Errorf("package details not found for %d", packageID)
	}
	result := &PackageInfo{PackageID: packageID, Name: strings.TrimSpace(entry.Data.Name)}
	for _, app := range entry.Data.Apps {
		if app.ID > 0 {
			result.Apps = append(result.Apps, PackageApp{AppID: app.ID, Name: strings.TrimSpace(app.Name)})
		}
	}
	if len(result.Apps) == 0 {
		return nil, fmt.Errorf("package %d contains no apps", packageID)
	}
	return result, nil
}

// FetchAppDetails queries Steam's appdetails API for full metadata and DLC lists.
func FetchAppDetails(appID int) (*GameInfo, error) {
	info, err := fetchAppDetails(appID)
	if err != nil || info == nil || len(info.DLCAppIDs) == 0 {
		return info, err
	}

	info.DLCNames = ResolveDLCNamesFromAppInfo(info.DLCAppIDs)
	for _, dlcID := range info.DLCAppIDs {
		if strings.TrimSpace(info.DLCNames[dlcID]) != "" {
			continue
		}
		dlcInfo, dlcErr := fetchAppDetails(dlcID)
		if dlcErr == nil && dlcInfo != nil {
			if name := strings.TrimSpace(dlcInfo.Name); name != "" {
				info.DLCNames[dlcID] = name
			}
		}
	}
	for _, dlcID := range info.DLCAppIDs {
		if strings.TrimSpace(info.DLCNames[dlcID]) == "" {
			info.DLCNames[dlcID] = fmt.Sprintf("App %d", dlcID)
		}
	}

	return info, nil
}

func fetchAppDetails(appID int) (*GameInfo, error) {
	if appID <= 0 {
		return nil, fmt.Errorf("invalid app ID: %d", appID)
	}

	endpoint := fmt.Sprintf("https://store.steampowered.com/api/appdetails?appids=%d&l=english", appID)
	resp, err := httpClient.Get(endpoint)
	if err != nil {
		return nil, fmt.Errorf("app details request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("steam appdetails returned status: %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed reading appdetails response: %w", err)
	}

	appIDKey := strconv.Itoa(appID)
	var rawMap map[string]struct {
		Success bool `json:"success"`
		Data    struct {
			Type             string   `json:"type"`
			Name             string   `json:"name"`
			SteamAppID       int      `json:"steam_appid"`
			ShortDescription string   `json:"short_description"`
			HeaderImage      string   `json:"header_image"`
			Developers       []string `json:"developers"`
			Publishers       []string `json:"publishers"`
			DLC              []int    `json:"dlc"`
			ReleaseDate      struct {
				Date string `json:"date"`
			} `json:"release_date"`
		} `json:"data"`
	}

	if err := json.Unmarshal(body, &rawMap); err != nil {
		return nil, fmt.Errorf("failed parsing appdetails JSON: %w", err)
	}

	entry, ok := rawMap[appIDKey]
	if !ok || !entry.Success {
		if name := ResolveAppNameFromAppInfo(appID); name != "" {
			return &GameInfo{AppID: appID, Name: name, Type: "app"}, nil
		}
		return nil, fmt.Errorf("app details not found or unreleased for app %d", appID)
	}

	return &GameInfo{
		AppID:            entry.Data.SteamAppID,
		Name:             entry.Data.Name,
		Type:             entry.Data.Type,
		ShortDescription: entry.Data.ShortDescription,
		HeaderImage:      entry.Data.HeaderImage,
		ReleaseDate:      entry.Data.ReleaseDate.Date,
		Developers:       entry.Data.Developers,
		Publishers:       entry.Data.Publishers,
		DLCAppIDs:        entry.Data.DLC,
	}, nil
}

// IsPlaceholderDLCName reports whether a name is empty or the generic "App N" fallback.
func IsPlaceholderDLCName(appID int, name string) bool {
	trimmed := strings.TrimSpace(name)
	return trimmed == "" || strings.EqualFold(trimmed, fmt.Sprintf("App %d", appID))
}

// ResolveDLCNamesFromAppInfo resolves DLC titles from Steam's local appinfo cache.
func ResolveDLCNamesFromAppInfo(appIDs []int) map[int]string {
	names := make(map[int]string, len(appIDs))
	for _, appID := range appIDs {
		if appID <= 0 {
			continue
		}
		if name := strings.TrimSpace(ResolveAppNameFromAppInfo(appID)); name != "" {
			names[appID] = name
		}
	}
	return names
}
