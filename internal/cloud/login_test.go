package cloud

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestPKCEChallengeVector(t *testing.T) {
	verifier := "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	want := "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"
	if got := pkceChallenge(verifier); got != want {
		t.Fatalf("expected challenge %q, got %q", want, got)
	}
}

func TestOAuthURLAndTokenBody(t *testing.T) {
	gdrive := oauthProviders["gdrive"]
	authURL := buildAuthURL(gdrive, "http://localhost:12345/callback", "state", "challenge")
	parsed, err := url.Parse(authURL)
	if err != nil {
		t.Fatal(err)
	}
	query := parsed.Query()
	if query.Get("client_id") != gdrive.clientID || query.Get("state") != "state" {
		t.Fatalf("unexpected auth query: %s", parsed.RawQuery)
	}
	if query.Get("code_challenge") != "challenge" || query.Get("code_challenge_method") != "S256" {
		t.Fatalf("missing PKCE parameters: %s", parsed.RawQuery)
	}
	if query.Get("access_type") != "offline" || query.Get("prompt") != "consent" {
		t.Fatalf("missing offline consent parameters: %s", parsed.RawQuery)
	}

	body, err := url.ParseQuery(tokenRequestBody(gdrive, "code", "http://localhost:12345/callback", "verifier"))
	if err != nil {
		t.Fatal(err)
	}
	if body.Get("grant_type") != "authorization_code" || body.Get("code_verifier") != "verifier" {
		t.Fatalf("unexpected token body: %s", body.Encode())
	}
	if body.Has("scope") {
		t.Fatal("gdrive token exchange must not repeat the scope")
	}

	onedrive := oauthProviders["onedrive"]
	body, err = url.ParseQuery(tokenRequestBody(onedrive, "code", "http://localhost:53682/", "verifier"))
	if err != nil {
		t.Fatal(err)
	}
	if body.Get("scope") != onedrive.scope {
		t.Fatalf("onedrive token body must include scope: %s", body.Encode())
	}
}

func TestExchangeCodeForTokenSurfacesProviderError(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusBadRequest,
			Status:     "400 Bad Request",
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(`{"error":"invalid_grant","error_description":"bad authorization code"}`)),
			Request:    r,
		}, nil
	})}

	_, err := exchangeCodeForToken(context.Background(), client, oauthProviders["gdrive"], "bad", "http://localhost/callback", "verifier")
	if err == nil || !strings.Contains(err.Error(), "bad authorization code") {
		t.Fatalf("expected provider error detail, got %v", err)
	}
}

func TestCallbackHandlerRejectsStateMismatch(t *testing.T) {
	callbacks := make(chan callbackResult, 1)
	handler := callbackHandler(oauthProviders["gdrive"], "expected", callbacks)
	req := httptest.NewRequest(http.MethodGet, "/callback?code=abc&state=wrong", nil)
	recorder := httptest.NewRecorder()

	handler(recorder, req)

	result := <-callbacks
	if result.err == nil {
		t.Fatal("expected state mismatch error")
	}
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 response, got %d", recorder.Code)
	}
}

func TestResolveAndWritePrivateToken(t *testing.T) {
	tmp := t.TempDir()
	setLegacyCloudHome(t, tmp)
	dir := filepath.Join(tmp, ".config", "CloudRedirect")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	configJSON := `{"provider":"local","stats_sync_enabled":true,"token_paths":{"gdrive":"tokens_gdrive.json"},"custom_keep":"yes"}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(configJSON), 0644); err != nil {
		t.Fatal(err)
	}

	tokenPath, err := resolveTokenPath("gdrive")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(dir, "tokens_gdrive.json"); tokenPath != want {
		t.Fatalf("expected token path %s, got %s", want, tokenPath)
	}
	if err := writeTokenFile(tokenPath, cloudTokenFile{AccessToken: "a", RefreshToken: "r", ExpiresAt: 123}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(tokenPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("expected token mode 0600, got %o", info.Mode().Perm())
	}
	data, err := os.ReadFile(tokenPath)
	if err != nil {
		t.Fatal(err)
	}
	var stored cloudTokenFile
	if err := json.Unmarshal(data, &stored); err != nil {
		t.Fatal(err)
	}
	if stored.RefreshToken != "r" || stored.ExpiresAt != 123 {
		t.Fatalf("unexpected token file: %+v", stored)
	}

	if err := setProviderConfig("gdrive", tokenPath); err != nil {
		t.Fatal(err)
	}
	updated, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(updated, &raw); err != nil {
		t.Fatal(err)
	}
	if string(raw["provider"]) != `"local"` || string(raw["remote_provider"]) != `"gdrive"` {
		t.Fatalf("provider not configured for local-first sync: %s", updated)
	}
	if string(raw["custom_keep"]) != `"yes"` {
		t.Fatalf("unrelated config field was dropped: %s", updated)
	}
	if !strings.Contains(string(updated), tokenPath) {
		t.Fatalf("token path missing from config: %s", updated)
	}
}

func TestSetProviderConfigSeedsFreshDefaults(t *testing.T) {
	tmp := t.TempDir()
	setLegacyCloudHome(t, tmp)
	dir := filepath.Join(tmp, ".config", "CloudRedirect")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	tokenPath := filepath.Join(dir, "tokens_gdrive.json")

	if err := setProviderConfig("gdrive", tokenPath); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg CloudConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Provider != "local" || cfg.RemoteProvider != "gdrive" || cfg.StatsSyncEnabled || cfg.SyncAchievements || cfg.SyncPlaytime {
		t.Fatalf("fresh config is missing local-first defaults: %s", data)
	}
}

func TestConfigDirRespectsXDGConfigHome(t *testing.T) {
	home := t.TempDir()
	xdgConfig := filepath.Join(home, "xdg-config")
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", xdgConfig)
	t.Setenv("XDG_DATA_HOME", "")

	want := filepath.Join(xdgConfig, "CloudRedirect")
	got, err := configDir()
	if err != nil || got != want {
		t.Fatalf("configDir() = %q, %v; want %q", got, err, want)
	}
	if err := os.MkdirAll(got, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(got, "config.json"), []byte(`{"provider":"local","remote_provider":"gdrive"}`), 0644); err != nil {
		t.Fatal(err)
	}
	tokenPath, err := resolveTokenPath("gdrive")
	if err != nil || tokenPath != filepath.Join(want, "tokens_gdrive.json") {
		t.Fatalf("resolveTokenPath() = %q, %v; want %q", tokenPath, err, filepath.Join(want, "tokens_gdrive.json"))
	}

	t.Setenv("XDG_CONFIG_HOME", "relative-config")
	got, err = configDir()
	if want := filepath.Join(home, ".config", "CloudRedirect"); err != nil || got != want {
		t.Fatalf("configDir() = %q, %v; want %q", got, err, want)
	}
}

func TestLoginWithDepsCompletesBrowserFlow(t *testing.T) {
	tmp := t.TempDir()
	setLegacyCloudHome(t, tmp)
	dir := filepath.Join(tmp, ".config", "CloudRedirect")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"provider":"local","stats_sync_enabled":true}`), 0644); err != nil {
		t.Fatal(err)
	}

	var authURL string
	openURL := func(rawURL string) error {
		authURL = rawURL
		parsed, err := url.Parse(rawURL)
		if err != nil {
			return err
		}
		callback, err := url.Parse(parsed.Query().Get("redirect_uri"))
		if err != nil {
			return err
		}
		query := callback.Query()
		query.Set("code", "auth-code")
		query.Set("state", parsed.Query().Get("state"))
		callback.RawQuery = query.Encode()
		resp, err := http.Get(callback.String())
		if err != nil {
			return err
		}
		return resp.Body.Close()
	}

	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, err
		}
		form, err := url.ParseQuery(string(body))
		if err != nil {
			return nil, err
		}
		if form.Get("code") != "auth-code" || form.Get("code_verifier") == "" {
			t.Errorf("unexpected token request: %s", form.Encode())
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Status:     "200 OK",
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(`{"access_token":"access","refresh_token":"refresh","expires_in":3600}`)),
			Request:    r,
		}, nil
	})}

	now := time.Unix(1795950000, 0).UTC()
	result, err := LoginWithDeps("gdrive", LoginDeps{
		OpenURL:    openURL,
		HTTPClient: client,
		Timeout:    5 * time.Second,
		Now:        func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Provider != "gdrive" || !result.BrowserOpened {
		t.Fatalf("unexpected login result: %+v", result)
	}
	if authURL == "" {
		t.Fatal("authorization URL was not passed to the browser opener")
	}
	tokenPath := filepath.Join(dir, "tokens_gdrive.json")
	if result.TokenPath != tokenPath {
		t.Fatalf("expected token path %s, got %s", tokenPath, result.TokenPath)
	}
	data, err := os.ReadFile(tokenPath)
	if err != nil {
		t.Fatal(err)
	}
	var token cloudTokenFile
	if err := json.Unmarshal(data, &token); err != nil {
		t.Fatal(err)
	}
	if token.RefreshToken != "refresh" || token.ExpiresAt != now.Add(time.Hour).Unix() {
		t.Fatalf("unexpected stored token: %+v", token)
	}
}
