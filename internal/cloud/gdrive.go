package cloud

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const gdriveFolderMime = "application/vnd.google-apps.folder"

type gdriveCredentials struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresAt    int64  `json:"expires_at"`
}

var gdriveHTTPClient = &http.Client{Timeout: 30 * time.Second}

// DeleteRemoteFolder removes an app's provider folder when the provider exposes
// folder deletion. The CloudRedirect CLI only deletes files, which leaves an
// empty app folder that later scans still discover.
func DeleteRemoteFolder(appID int, accountID string) (bool, error) {
	if appID <= 0 {
		return false, fmt.Errorf("invalid app ID: %d", appID)
	}
	provider, err := RemoteProvider()
	if err != nil {
		return false, err
	}
	if provider != "gdrive" {
		return false, nil
	}
	return deleteGDriveAppFolder(appID, accountID)
}

func deleteGDriveAppFolder(appID int, accountID string) (bool, error) {
	token, err := gdriveAccessToken()
	if err != nil {
		return false, err
	}
	rootID, err := gdriveFindChild(token, "root", "CloudRedirect")
	if err != nil {
		return false, err
	}
	if rootID == "" {
		return false, nil
	}
	accountFolderID, err := gdriveFindChild(token, rootID, accountID)
	if err != nil {
		return false, err
	}
	if accountFolderID == "" {
		return false, nil
	}
	appFolderID, err := gdriveFindChild(token, accountFolderID, fmt.Sprintf("%d", appID))
	if err != nil {
		return false, err
	}
	if appFolderID == "" {
		return false, nil
	}
	return true, gdriveDeleteFile(token, appFolderID)
}

func gdriveAccessToken() (string, error) {
	cfg, err := GetCloudConfig()
	if err != nil {
		return "", err
	}
	path := ProviderTokenPath(cfg, "gdrive")
	if path == "" {
		return "", fmt.Errorf("gdrive token path is not configured")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read gdrive token: %w", err)
	}
	var creds gdriveCredentials
	if err := json.Unmarshal(data, &creds); err != nil {
		return "", fmt.Errorf("parse gdrive token: %w", err)
	}
	if creds.AccessToken != "" && time.Now().Unix() < creds.ExpiresAt-60 {
		return creds.AccessToken, nil
	}
	if creds.RefreshToken == "" {
		return "", fmt.Errorf("gdrive token has no refresh token")
	}
	return gdriveRefreshToken(creds.RefreshToken)
}

func gdriveRefreshToken(refreshToken string) (string, error) {
	clientID, clientSecret, ok := gdriveOAuthClient()
	if !ok {
		return "", fmt.Errorf("gdrive OAuth client is not configured")
	}
	form := url.Values{
		"client_id":     {clientID},
		"client_secret": {clientSecret},
		"refresh_token": {refreshToken},
		"grant_type":    {"refresh_token"},
	}
	resp, err := gdriveHTTPClient.PostForm("https://oauth2.googleapis.com/token", form)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("gdrive token refresh failed (%s): %s", resp.Status, strings.TrimSpace(string(body)))
	}
	var payload struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return "", err
	}
	if payload.AccessToken == "" {
		return "", fmt.Errorf("gdrive token refresh returned no access token")
	}
	return payload.AccessToken, nil
}

func gdriveFindChild(token, parentID, name string) (string, error) {
	query := fmt.Sprintf("name='%s' and mimeType='%s' and '%s' in parents and trashed=false",
		gdriveEscape(name), gdriveFolderMime, gdriveEscape(parentID))
	params := url.Values{
		"q":        {query},
		"fields":   {"files(id,name)"},
		"spaces":   {"drive"},
		"pageSize": {"10"},
	}
	var payload struct {
		Files []struct {
			ID string `json:"id"`
		} `json:"files"`
	}
	if err := gdriveJSON(token, http.MethodGet, "https://www.googleapis.com/drive/v3/files?"+params.Encode(), nil, &payload); err != nil {
		return "", err
	}
	if len(payload.Files) == 0 {
		return "", nil
	}
	return payload.Files[0].ID, nil
}

func gdriveDeleteFile(token, fileID string) error {
	err := gdriveJSON(token, http.MethodDelete, "https://www.googleapis.com/drive/v3/files/"+url.PathEscape(fileID), nil, nil)
	if err != nil && strings.Contains(err.Error(), "404") {
		return nil
	}
	return err
}

func gdriveJSON(token, method, endpoint string, body io.Reader, out any) error {
	req, err := http.NewRequest(method, endpoint, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, data, err := gdriveDo(req)
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("gdrive HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(data)))
	}
	if out == nil || len(data) == 0 {
		return nil
	}
	return json.Unmarshal(data, out)
}

func gdriveDo(req *http.Request) (*http.Response, []byte, error) {
	delays := []time.Duration{0, 5 * time.Second, 15 * time.Second, 30 * time.Second, 60 * time.Second}
	var lastErr error
	for _, delay := range delays {
		if delay > 0 {
			time.Sleep(delay)
		}
		resp, err := gdriveHTTPClient.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		if resp.StatusCode == http.StatusTooManyRequests ||
			(resp.StatusCode == http.StatusForbidden && bytes.Contains(data, []byte("rateLimitExceeded"))) {
			lastErr = fmt.Errorf("gdrive HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(data)))
			continue
		}
		return resp, data, nil
	}
	return nil, nil, lastErr
}

func gdriveEscape(value string) string {
	value = strings.ReplaceAll(value, `\`, `\\`)
	return strings.ReplaceAll(value, `'`, `\'`)
}
