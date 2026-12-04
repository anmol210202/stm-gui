package steam

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const steamID64Base = 76561197960265728

var (
	familyAccountRe = regexp.MustCompile(`"accountid"\s+"(\d+)"`)
	userdataIDRe    = regexp.MustCompile(`^\d+$`)
)

// FamilyOwnedGames returns AppIDs owned by the current account or any public
// Steam Family member. Profiles that are private are skipped.
func FamilyOwnedGames(apiKey string) (map[int]string, []uint32) {
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" {
		return nil, nil
	}
	steamDir, err := FindSteamDir()
	if err != nil || steamDir == "" {
		return nil, nil
	}
	accounts := FamilyAccountIDs(steamDir)
	games := make(map[int]string)
	for _, accountID := range accounts {
		owned, err := fetchOwnedGames(apiKey, uint64(steamID64Base)+uint64(accountID))
		if err != nil {
			continue
		}
		for appID, name := range owned {
			games[appID] = name
		}
	}
	return games, accounts
}

// FamilyAccountIDs reads the Steam Family member account IDs from localconfig.
func FamilyAccountIDs(steamDir string) []uint32 {
	seen := make(map[uint32]bool)
	if steamDir != "" {
		paths, _ := filepath.Glob(filepath.Join(steamDir, "userdata", "*", "config", "localconfig.vdf"))
		for _, path := range paths {
			accountID := filepath.Base(filepath.Dir(filepath.Dir(path)))
			if userdataIDRe.MatchString(accountID) {
				if id, err := strconv.ParseUint(accountID, 10, 32); err == nil && id > 0 {
					seen[uint32(id)] = true
				}
			}
			data, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			index := strings.Index(string(data), `"FamilyGroup"`)
			if index < 0 {
				continue
			}
			for _, match := range familyAccountRe.FindAllStringSubmatch(string(data)[index:], -1) {
				if len(match) < 2 {
					continue
				}
				if id, err := strconv.ParseUint(match[1], 10, 32); err == nil && id > 0 {
					seen[uint32(id)] = true
				}
			}
		}
	}
	result := make([]uint32, 0, len(seen))
	for id := range seen {
		result = append(result, id)
	}
	sort.Slice(result, func(i, j int) bool { return result[i] < result[j] })
	return result
}

// FamilySharedGames returns the complete Steam Family library using a Steam
// Store webapi_token. Unlike the public-profile path, this includes private
// family members.
func FamilySharedGames(accessToken string) (map[int]string, error) {
	accessToken = strings.TrimSpace(accessToken)
	if accessToken == "" {
		return nil, fmt.Errorf("Steam webapi_token is empty")
	}
	client := &http.Client{Timeout: 20 * time.Second}
	groupURL := "https://api.steampowered.com/IFamilyGroupsService/GetFamilyGroupForUser/v1/?" + url.Values{
		"access_token": {accessToken},
	}.Encode()
	resp, err := client.Get(groupURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("family group API returned HTTP %d", resp.StatusCode)
	}
	var groupPayload struct {
		Response struct {
			FamilyGroupID json.RawMessage `json:"family_groupid"`
			NotMember     bool            `json:"is_not_member_of_any_group"`
		} `json:"response"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&groupPayload); err != nil {
		return nil, err
	}
	if groupPayload.Response.NotMember {
		return nil, fmt.Errorf("account is not in a Steam Family")
	}
	groupID := strings.Trim(strings.TrimSpace(string(groupPayload.Response.FamilyGroupID)), `"`)
	if groupID == "" || groupID == "null" {
		return nil, fmt.Errorf("Steam Family group ID was not returned")
	}

	appsURL := "https://api.steampowered.com/IFamilyGroupsService/GetSharedLibraryApps/v1/?" + url.Values{
		"access_token":   {accessToken},
		"family_groupid": {groupID},
		"include_own":    {"true"},
		"include_free":   {"true"},
		"language":       {"english"},
	}.Encode()
	resp, err = client.Get(appsURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("shared library API returned HTTP %d", resp.StatusCode)
	}
	var appsPayload struct {
		Response struct {
			Apps []struct {
				AppID int    `json:"appid"`
				Name  string `json:"name"`
			} `json:"apps"`
		} `json:"response"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&appsPayload); err != nil {
		return nil, err
	}
	games := make(map[int]string, len(appsPayload.Response.Apps))
	for _, app := range appsPayload.Response.Apps {
		if app.AppID > 0 {
			games[app.AppID] = app.Name
		}
	}
	return games, nil
}

func fetchOwnedGames(apiKey string, steamID64 uint64) (map[int]string, error) {
	endpoint := "https://api.steampowered.com/IPlayerService/GetOwnedGames/v1/?" + url.Values{
		"key":                       {apiKey},
		"steamid":                   {strconv.FormatUint(steamID64, 10)},
		"include_appinfo":           {"1"},
		"include_played_free_games": {"1"},
	}.Encode()
	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Get(endpoint)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("steam owned-games API returned HTTP %d", resp.StatusCode)
	}
	var payload struct {
		Response struct {
			Games []struct {
				AppID int    `json:"appid"`
				Name  string `json:"name"`
			} `json:"games"`
		} `json:"response"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, err
	}
	games := make(map[int]string, len(payload.Response.Games))
	for _, game := range payload.Response.Games {
		if game.AppID > 0 {
			games[game.AppID] = game.Name
		}
	}
	return games, nil
}
