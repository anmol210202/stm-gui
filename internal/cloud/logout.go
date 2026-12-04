package cloud

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// LogoutResult describes what was removed during a cloud logout.
type LogoutResult struct {
	Provider           string   `json:"provider"`
	TokenPath          string   `json:"token_path,omitempty"`
	TokenRemoved       bool     `json:"token_removed"`
	Revoked            bool     `json:"revoked"`
	RevokeError        string   `json:"revoke_error,omitempty"`
	ConfigUpdated      bool     `json:"config_updated"`
	RemainingProviders []string `json:"remaining_providers,omitempty"`
}

// LogoutDeps injects the HTTP client used for provider revocation.
type LogoutDeps struct {
	HTTPClient *http.Client
}

// Logout removes a provider's local token and clears matching config entries.
// Saves, storage, and the provider's server-side token are left alone except
// for the Google revocation call.
func Logout(provider string) (*LogoutResult, error) {
	return LogoutWithDeps(provider, LogoutDeps{})
}

// LogoutWithDeps is Logout with injectable dependencies for tests.
func LogoutWithDeps(provider string, deps LogoutDeps) (*LogoutResult, error) {
	name, err := canonicalLoginProvider(provider)
	if err != nil {
		return nil, err
	}
	cfg, err := GetCloudConfig()
	if err != nil {
		return nil, err
	}

	result := &LogoutResult{Provider: name}
	tokenPath := ProviderTokenPath(cfg, name)
	if tokenPath != "" {
		confined, err := confineConfigPath(ResolveCloudRoot(), tokenPath)
		if err != nil {
			return nil, fmt.Errorf("refusing unsafe token path: %w", err)
		}
		tokenPath = confined
	}
	result.TokenPath = tokenPath

	refreshToken := readRefreshToken(tokenPath)
	if refreshToken != "" && name == "gdrive" {
		if err := revokeGoogleToken(deps.HTTPClient, refreshToken); err != nil {
			result.RevokeError = err.Error()
		} else {
			result.Revoked = true
		}
	}

	if tokenPath != "" {
		if err := os.Remove(tokenPath); err == nil {
			result.TokenRemoved = true
		} else if !os.IsNotExist(err) {
			return nil, fmt.Errorf("failed removing token %s: %w", tokenPath, err)
		}
	}

	updated, remaining, err := clearProviderConfig(name, tokenPath)
	if err != nil {
		return nil, err
	}
	result.ConfigUpdated = updated
	result.RemainingProviders = remaining
	return result, nil
}

// LogoutAll removes every provider token referenced by the CloudRedirect config.
func LogoutAll() ([]*LogoutResult, error) {
	providers, err := configuredProviders()
	if err != nil {
		return nil, err
	}
	if len(providers) == 0 {
		return nil, nil
	}
	results := make([]*LogoutResult, 0, len(providers))
	for _, provider := range providers {
		result, err := Logout(provider)
		if err != nil {
			return results, err
		}
		results = append(results, result)
	}
	return results, nil
}

func configuredProviders() ([]string, error) {
	cfg, err := GetCloudConfig()
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool)
	add := func(provider string) {
		if provider == "" {
			return
		}
		if name, err := canonicalLoginProvider(provider); err == nil {
			seen[name] = true
		}
	}
	add(cfg.RemoteProvider)
	add(cfg.Provider)
	for provider := range cfg.TokenPaths {
		add(provider)
	}
	providers := make([]string, 0, len(seen))
	for provider := range seen {
		providers = append(providers, provider)
	}
	sort.Strings(providers)
	return providers, nil
}

func readRefreshToken(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var token cloudTokenFile
	if err := json.Unmarshal(data, &token); err != nil {
		return ""
	}
	return strings.TrimSpace(token.RefreshToken)
}

func revokeGoogleToken(client *http.Client, token string) error {
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	endpoint := "https://oauth2.googleapis.com/revoke"
	req, err := http.NewRequest(http.MethodPost, endpoint, strings.NewReader(url.Values{"token": {token}}.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("provider revocation returned HTTP %s", resp.Status)
	}
	return nil
}

func clearProviderConfig(provider, tokenPath string) (bool, []string, error) {
	cfgDir := ResolveCloudRoot()
	cfgPath := filepath.Join(cfgDir, "config.json")
	raw := map[string]json.RawMessage{}
	data, err := os.ReadFile(cfgPath)
	if err != nil && !os.IsNotExist(err) {
		return false, nil, err
	}
	if len(data) > 0 {
		if err := json.Unmarshal(data, &raw); err != nil {
			return false, nil, fmt.Errorf("malformed CloudRedirect config: %w", err)
		}
	}

	changed := false
	if existing, ok := raw["remote_provider"]; ok {
		var current string
		if json.Unmarshal(existing, &current) == nil && strings.EqualFold(strings.TrimSpace(current), provider) {
			raw["remote_provider"], _ = json.Marshal("")
			changed = true
		}
	}
	if existing, ok := raw["provider"]; ok {
		var current string
		if json.Unmarshal(existing, &current) == nil && strings.EqualFold(strings.TrimSpace(current), provider) {
			raw["provider"], _ = json.Marshal("local")
			changed = true
		}
	}

	remaining := map[string]json.RawMessage{}
	if existing, ok := raw["token_paths"]; ok && string(existing) != "null" {
		if err := json.Unmarshal(existing, &remaining); err != nil {
			return false, nil, fmt.Errorf("malformed CloudRedirect token_paths: %w", err)
		}
	}
	if _, ok := remaining[provider]; ok {
		delete(remaining, provider)
		changed = true
	}
	if tokenPath != "" {
		if existing, ok := raw["token_path"]; ok {
			var current string
			if json.Unmarshal(existing, &current) == nil {
				current = resolveConfigPath(cfgDir, current)
				if filepath.Clean(current) == filepath.Clean(tokenPath) {
					raw["token_path"], _ = json.Marshal("")
					changed = true
				}
			}
		}
	}
	if changed {
		if len(remaining) > 0 {
			encoded, err := json.Marshal(remaining)
			if err != nil {
				return false, nil, err
			}
			raw["token_paths"] = encoded
		} else {
			delete(raw, "token_paths")
		}
		output, err := json.MarshalIndent(raw, "", "  ")
		if err != nil {
			return false, nil, err
		}
		if err := writeFileAtomic(cfgPath, append(output, '\n'), 0644); err != nil {
			return false, nil, err
		}
	}

	providers := make([]string, 0, len(remaining))
	for name := range remaining {
		providers = append(providers, name)
	}
	sort.Strings(providers)
	return changed, providers, nil
}
