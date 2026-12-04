package cloud

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

func runRemoteWithRetry(timeout time.Duration, cli string, args ...string) ([]byte, error) {
	const attempts = 3
	var out []byte
	var err error
	for attempt := 0; attempt < attempts; attempt++ {
		out, err = runCLI(timeout, cli, args...)
		if err == nil {
			return out, nil
		}
		if attempt+1 < attempts {
			time.Sleep(time.Duration(attempt+1) * time.Second)
		}
	}
	return out, err
}

// RemoteProvider returns the configured remote cloud provider.
func RemoteProvider() (string, error) {
	cfg, err := GetCloudConfig()
	if err != nil {
		return "", err
	}
	provider := CloudSyncProvider(cfg)
	if provider == "" {
		return "", fmt.Errorf("no remote cloud provider configured")
	}
	return provider, nil
}

// RemoteAppIDs lists app folders currently present in the provider.
func RemoteAppIDs(accountID string) ([]int, error) {
	provider, err := RemoteProvider()
	if err != nil {
		return nil, err
	}
	accountID = strings.TrimSpace(accountID)
	if accountID == "" {
		return nil, fmt.Errorf("account ID is required")
	}
	cli := ResolveCLIPath()
	out, err := runRemoteWithRetry(longCommandTimeout, cli, "list-remote-app-ids", provider, accountID)
	if err != nil {
		return nil, fmt.Errorf("cloud_redirect_cli list-remote-app-ids: %w", err)
	}
	raw := ParseLastJSON(string(out))
	if raw == "" {
		return nil, fmt.Errorf("cloud_redirect_cli returned no JSON")
	}
	var payload struct {
		Success bool     `json:"success"`
		AppIDs  []string `json:"app_ids"`
		Error   string   `json:"error"`
	}
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		return nil, err
	}
	if !payload.Success {
		if payload.Error != "" {
			return nil, fmt.Errorf("%s", payload.Error)
		}
		return nil, fmt.Errorf("cloud_redirect_cli did not list remote apps")
	}
	ids := make([]int, 0, len(payload.AppIDs))
	for _, value := range payload.AppIDs {
		id, err := strconv.Atoi(strings.TrimSpace(value))
		if err == nil && id > 0 {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// RemoteAppFiles lists the files stored for one remote app.
func RemoteAppFiles(appID int, accountID string) ([]string, error) {
	if appID <= 0 {
		return nil, fmt.Errorf("invalid app ID: %d", appID)
	}
	provider, err := RemoteProvider()
	if err != nil {
		return nil, err
	}
	cli := ResolveCLIPath()
	out, err := runRemoteWithRetry(longCommandTimeout, cli, "list-remote-app-files", provider, accountID, strconv.Itoa(appID))
	if err != nil {
		return nil, fmt.Errorf("cloud_redirect_cli list-remote-app-files: %w", err)
	}
	raw := ParseLastJSON(string(out))
	if raw == "" {
		return nil, fmt.Errorf("cloud_redirect_cli returned no JSON")
	}
	var payload struct {
		Success  bool   `json:"success"`
		Complete bool   `json:"complete"`
		Error    string `json:"error"`
		Files    []struct {
			Path string `json:"path"`
		} `json:"files"`
	}
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		return nil, err
	}
	if !payload.Success {
		if payload.Error != "" {
			return nil, fmt.Errorf("%s", payload.Error)
		}
		return nil, fmt.Errorf("cloud_redirect_cli did not list files for app %d", appID)
	}
	paths := make([]string, 0, len(payload.Files))
	for _, file := range payload.Files {
		paths = append(paths, file.Path)
	}
	return paths, nil
}

// DeleteRemoteApp removes an app's remote CloudRedirect state.
func DeleteRemoteApp(appID int, accountID string) error {
	if appID <= 0 {
		return fmt.Errorf("invalid app ID: %d", appID)
	}
	provider, err := RemoteProvider()
	if err != nil {
		return err
	}
	cli := ResolveCLIPath()
	out, err := runRemoteWithRetry(longCommandTimeout, cli, "delete-remote-app", provider, accountID, strconv.Itoa(appID))
	if err != nil {
		return fmt.Errorf("cloud_redirect_cli delete-remote-app: %w", err)
	}
	raw := ParseLastJSON(string(out))
	if raw == "" {
		return fmt.Errorf("cloud_redirect_cli returned no JSON")
	}
	var payload struct {
		Success bool   `json:"success"`
		Deleted int    `json:"deleted"`
		Failed  int    `json:"failed"`
		Error   string `json:"error"`
	}
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		return err
	}
	if !payload.Success || payload.Failed > 0 {
		if payload.Error != "" {
			return fmt.Errorf("%s", payload.Error)
		}
		return fmt.Errorf("cloud_redirect_cli could not delete app %d", appID)
	}
	return nil
}
