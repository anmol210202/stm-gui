package cloud

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"stm/internal/paths"
)

const (
	defaultLoginTimeout  = 5 * time.Minute
	tokenExchangeTimeout = 30 * time.Second
)

type oauthProvider struct {
	name                string
	clientID            string
	clientSecret        string
	scope               string
	authURL             string
	tokenURL            string
	fixedPort           string
	callbackPath        string
	accessType          string
	includeScopeInToken bool
}

var oauthProviders = map[string]oauthProvider{
	"gdrive": {
		name:         "gdrive",
		clientID:     "1072944905499-vm2v2i5dvn0a0d2o4ca36i1vge8cvbn0.apps.googleusercontent.com",
		clientSecret: "v6V3fKV_zWU7iw1DrpO1rknX",
		scope:        "https://www.googleapis.com/auth/drive.file",
		authURL:      "https://accounts.google.com/o/oauth2/v2/auth",
		tokenURL:     "https://oauth2.googleapis.com/token",
		callbackPath: "/callback",
		accessType:   "offline",
	},
	"onedrive": {
		name:                "onedrive",
		clientID:            "b15665d9-eda6-4092-8539-0eec376afd59",
		clientSecret:        "qtyfaBBYA403=unZUP40~_#",
		scope:               "Files.ReadWrite offline_access",
		authURL:             "https://login.microsoftonline.com/common/oauth2/v2.0/authorize",
		tokenURL:            "https://login.microsoftonline.com/common/oauth2/v2.0/token",
		fixedPort:           "53682",
		callbackPath:        "/",
		includeScopeInToken: true,
	},
}

// LoginResult describes a completed CloudRedirect OAuth login.
type LoginResult struct {
	Provider      string `json:"provider"`
	TokenPath     string `json:"token_path"`
	AuthURL       string `json:"auth_url,omitempty"`
	BrowserOpened bool   `json:"browser_opened"`
}

// LoginDeps injects the browser, HTTP transport, listener, and clock used by LoginWithDeps.
type LoginDeps struct {
	Context    context.Context
	OpenURL    func(string) error
	OnAuthURL  func(string)
	HTTPClient *http.Client
	Listen     func(network, address string) (net.Listener, error)
	Timeout    time.Duration
	Now        func() time.Time
}

// Login authenticates a cloud provider through the browser without Lumen.
func Login(provider string) (*LoginResult, error) {
	return LoginWithDeps(provider, LoginDeps{})
}

// LoginWithDeps is Login with injectable dependencies for tests and headless callers.
func LoginWithDeps(provider string, deps LoginDeps) (*LoginResult, error) {
	name, err := canonicalLoginProvider(provider)
	if err != nil {
		return nil, err
	}
	p := oauthProviders[name]

	ctx := deps.Context
	if ctx == nil {
		ctx = context.Background()
	}
	if deps.Timeout <= 0 {
		deps.Timeout = defaultLoginTimeout
	}
	if deps.HTTPClient == nil {
		deps.HTTPClient = &http.Client{Timeout: tokenExchangeTimeout}
	}
	if deps.Listen == nil {
		deps.Listen = net.Listen
	}
	if deps.OpenURL == nil {
		deps.OpenURL = defaultOpenBrowser
	}
	if deps.Now == nil {
		deps.Now = time.Now
	}

	address := "127.0.0.1:0"
	if p.fixedPort != "" {
		address = "127.0.0.1:" + p.fixedPort
	}
	listener, err := deps.Listen("tcp", address)
	if err != nil {
		if p.fixedPort != "" {
			return nil, fmt.Errorf("cannot bind OAuth callback port %s; close whatever is using it: %w", p.fixedPort, err)
		}
		return nil, fmt.Errorf("cannot start OAuth callback listener: %w", err)
	}

	state, err := randomToken(32)
	if err != nil {
		_ = listener.Close()
		return nil, err
	}
	verifier, err := randomToken(64)
	if err != nil {
		_ = listener.Close()
		return nil, err
	}
	challenge := pkceChallenge(verifier)

	port, err := listenerPort(listener)
	if err != nil {
		_ = listener.Close()
		return nil, err
	}
	redirectURI := "http://localhost:" + port + p.callbackPath
	authURL := buildAuthURL(p, redirectURI, state, challenge)
	if deps.OnAuthURL != nil {
		deps.OnAuthURL(authURL)
	}

	callbacks := make(chan callbackResult, 1)
	server := &http.Server{Handler: callbackHandler(p, state, callbacks)}
	go func() { _ = server.Serve(listener) }()

	openErr := deps.OpenURL(authURL)
	callback, err := waitForCallback(ctx, callbacks, deps.Timeout)
	_ = server.Close()
	if err != nil {
		return nil, err
	}
	if callback.err != nil {
		return nil, callback.err
	}

	token, err := exchangeCodeForToken(ctx, deps.HTTPClient, p, callback.code, redirectURI, verifier)
	if err != nil {
		return nil, err
	}
	tokenPath, err := resolveTokenPath(name)
	if err != nil {
		return nil, err
	}
	expiresAt := token.ExpiresAt
	if expiresAt == 0 {
		expiresAt = deps.Now().Add(time.Duration(token.ExpiresIn) * time.Second).Unix()
	}
	tokenFile := cloudTokenFile{
		AccessToken:  token.AccessToken,
		RefreshToken: token.RefreshToken,
		ExpiresAt:    expiresAt,
	}
	if err := writeTokenFile(tokenPath, tokenFile); err != nil {
		return nil, err
	}
	if err := setProviderConfig(name, tokenPath); err != nil {
		return nil, err
	}

	return &LoginResult{
		Provider:      name,
		TokenPath:     tokenPath,
		AuthURL:       authURL,
		BrowserOpened: openErr == nil,
	}, nil
}

func canonicalLoginProvider(provider string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "gdrive", "google", "google_drive":
		return "gdrive", nil
	case "onedrive", "microsoft":
		return "onedrive", nil
	default:
		return "", fmt.Errorf("unsupported cloud provider %q; use gdrive or onedrive", provider)
	}
}

func randomToken(length int) (string, error) {
	buf := make([]byte, length)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("cannot generate OAuth state: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf)[:length], nil
}

func pkceChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func gdriveOAuthClient() (string, string, bool) {
	p, ok := oauthProviders["gdrive"]
	if !ok || p.clientID == "" || p.clientSecret == "" {
		return "", "", false
	}
	return p.clientID, p.clientSecret, true
}

func buildAuthURL(p oauthProvider, redirectURI, state, challenge string) string {
	query := url.Values{}
	query.Set("client_id", p.clientID)
	query.Set("redirect_uri", redirectURI)
	query.Set("response_type", "code")
	query.Set("scope", p.scope)
	if p.accessType != "" {
		query.Set("access_type", p.accessType)
	}
	query.Set("prompt", "consent")
	query.Set("state", state)
	query.Set("code_challenge", challenge)
	query.Set("code_challenge_method", "S256")
	return p.authURL + "?" + query.Encode()
}

func tokenRequestBody(p oauthProvider, code, redirectURI, verifier string) string {
	body := url.Values{}
	body.Set("code", code)
	body.Set("client_id", p.clientID)
	body.Set("client_secret", p.clientSecret)
	body.Set("redirect_uri", redirectURI)
	body.Set("grant_type", "authorization_code")
	body.Set("code_verifier", verifier)
	if p.includeScopeInToken {
		body.Set("scope", p.scope)
	}
	return body.Encode()
}

type callbackResult struct {
	code  string
	state string
	err   error
}

func callbackHandler(p oauthProvider, expectedState string, callbacks chan<- callbackResult) http.HandlerFunc {
	var once sync.Once
	return func(w http.ResponseWriter, r *http.Request) {
		result := callbackResult{}
		if r.URL.Path != p.callbackPath {
			result.err = fmt.Errorf("unexpected OAuth callback path %q", r.URL.Path)
		} else if providerErr := r.URL.Query().Get("error"); providerErr != "" {
			description := r.URL.Query().Get("error_description")
			if description == "" {
				description = providerErr
			}
			result.err = fmt.Errorf("provider denied authorization: %s", description)
		} else {
			result.code = r.URL.Query().Get("code")
			result.state = r.URL.Query().Get("state")
			if result.state != expectedState {
				result.err = errors.New("OAuth state mismatch; discard this login attempt and retry")
			} else if result.code == "" {
				result.err = errors.New("OAuth callback did not include an authorization code")
			}
		}

		defer once.Do(func() { callbacks <- result })

		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if result.err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, "<html><body><h1>Sign-in failed</h1><p>You can close this window and retry.</p></body></html>")
			return
		}
		_, _ = io.WriteString(w, "<html><body><h1>Signed in</h1><p>You can close this window and return to stm.</p></body></html>")
	}
}

func waitForCallback(ctx context.Context, callbacks <-chan callbackResult, timeout time.Duration) (callbackResult, error) {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case result := <-callbacks:
		return result, nil
	case <-ctx.Done():
		return callbackResult{}, ctx.Err()
	case <-timer.C:
		return callbackResult{}, fmt.Errorf("timed out after %s waiting for browser authorization", timeout)
	}
}

func listenerPort(listener net.Listener) (string, error) {
	_, port, err := net.SplitHostPort(listener.Addr().String())
	if err != nil || port == "" {
		return "", fmt.Errorf("cannot determine OAuth callback port: %w", err)
	}
	return port, nil
}

type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int64  `json:"expires_in"`
	ExpiresAt    int64  `json:"expires_at"`
}

func exchangeCodeForToken(ctx context.Context, client *http.Client, p oauthProvider, code, redirectURI, verifier string) (*tokenResponse, error) {
	body := tokenRequestBody(p, code, redirectURI, verifier)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.tokenURL, strings.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("cannot build token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("token exchange failed: %w", err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("cannot read token response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var oauthErr struct {
			Error            string `json:"error"`
			ErrorDescription string `json:"error_description"`
		}
		if json.Unmarshal(data, &oauthErr) == nil && oauthErr.Error != "" {
			detail := oauthErr.ErrorDescription
			if detail == "" {
				detail = oauthErr.Error
			}
			return nil, fmt.Errorf("token exchange failed: %s", detail)
		}
		return nil, fmt.Errorf("token exchange failed with HTTP %s", resp.Status)
	}

	var token tokenResponse
	if err := json.Unmarshal(data, &token); err != nil {
		return nil, errors.New("token exchange returned invalid JSON")
	}
	if token.RefreshToken == "" {
		return nil, errors.New("token exchange did not return a refresh token")
	}
	return &token, nil
}

type cloudTokenFile struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresAt    int64  `json:"expires_at"`
}

func configDir() (string, error) {
	dir := paths.CloudRedirectConfigDir()
	if !filepath.IsAbs(dir) {
		return "", errors.New("HOME is not set")
	}
	return dir, nil
}

func resolveTokenPath(provider string) (string, error) {
	dir, err := configDir()
	if err != nil {
		return "", err
	}
	cfgPath := filepath.Join(dir, "config.json")
	data, err := os.ReadFile(cfgPath)
	if err != nil && !os.IsNotExist(err) {
		return "", fmt.Errorf("cannot read CloudRedirect config: %w", err)
	}

	var cfg struct {
		Provider       string            `json:"provider"`
		RemoteProvider string            `json:"remote_provider"`
		TokenPath      string            `json:"token_path"`
		TokenPaths     map[string]string `json:"token_paths"`
	}
	if len(data) > 0 {
		if err := json.Unmarshal(data, &cfg); err != nil {
			return "", fmt.Errorf("malformed CloudRedirect config: %w", err)
		}
	}

	candidate := cfg.TokenPaths[provider]
	if candidate == "" && (cfg.Provider == provider || cfg.RemoteProvider == provider) {
		candidate = cfg.TokenPath
	}
	if candidate == "" {
		return filepath.Join(dir, "tokens_"+provider+".json"), nil
	}
	return confineConfigPath(dir, candidate)
}

func confineConfigPath(dir, candidate string) (string, error) {
	if strings.ContainsAny(candidate, "\x00\n\r") {
		return "", errors.New("CloudRedirect token path contains invalid characters")
	}
	for _, segment := range strings.FieldsFunc(candidate, func(r rune) bool { return r == '/' || r == '\\' }) {
		if segment == ".." {
			return "", errors.New("CloudRedirect token path cannot contain parent directories")
		}
	}
	if filepath.IsAbs(candidate) {
		cleaned := filepath.Clean(candidate)
		if !strings.HasPrefix(cleaned, dir+string(os.PathSeparator)) {
			return "", fmt.Errorf("CloudRedirect token path %q is outside %s", candidate, dir)
		}
		return cleaned, nil
	}
	return filepath.Join(dir, candidate), nil
}

func setProviderConfig(provider, tokenPath string) error {
	dir, err := configDir()
	if err != nil {
		return err
	}
	cfgPath := filepath.Join(dir, "config.json")
	data, err := os.ReadFile(cfgPath)
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("cannot read CloudRedirect config: %w", err)
	}

	raw := map[string]json.RawMessage{}
	if len(data) > 0 {
		if err := json.Unmarshal(data, &raw); err != nil {
			return fmt.Errorf("malformed CloudRedirect config: %w", err)
		}
	}

	for _, key := range []string{"stats_sync_enabled", "sync_achievements", "sync_playtime"} {
		if _, ok := raw[key]; !ok {
			raw[key] = []byte("false")
		}
	}

	providerJSON, err := json.Marshal(provider)
	if err != nil {
		return err
	}
	nativeProvider := ""
	if rawProvider, ok := raw["provider"]; ok {
		_ = json.Unmarshal(rawProvider, &nativeProvider)
	}
	if nativeProvider == "" || !IsLocalProvider(nativeProvider) {
		localJSON, err := json.Marshal("local")
		if err != nil {
			return err
		}
		raw["provider"] = localJSON
	}
	raw["remote_provider"] = providerJSON

	paths := map[string]json.RawMessage{}
	if existing, ok := raw["token_paths"]; ok && string(existing) != "null" {
		if err := json.Unmarshal(existing, &paths); err != nil {
			return fmt.Errorf("malformed CloudRedirect token_paths: %w", err)
		}
	}
	if paths == nil {
		paths = map[string]json.RawMessage{}
	}
	pathJSON, err := json.Marshal(tokenPath)
	if err != nil {
		return err
	}
	paths[provider] = pathJSON
	raw["token_paths"], err = json.Marshal(paths)
	if err != nil {
		return err
	}

	output, err := json.MarshalIndent(raw, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(cfgPath, append(output, '\n'), 0644)
}

func writeTokenFile(path string, token cloudTokenFile) error {
	data, err := json.MarshalIndent(token, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(path, append(data, '\n'), 0600)
}

func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

func defaultOpenBrowser(rawURL string) error {
	if rawURL == "" {
		return errors.New("empty authorization URL")
	}
	for _, candidate := range [][]string{
		{"xdg-open", rawURL},
		{"gio", "open", rawURL},
		{"open", rawURL},
	} {
		if _, err := exec.LookPath(candidate[0]); err != nil {
			continue
		}
		cmd := exec.Command(candidate[0], candidate[1:]...)
		cmd.Stdout = io.Discard
		cmd.Stderr = io.Discard
		if err := cmd.Start(); err == nil {
			go func() { _ = cmd.Wait() }()
			return nil
		}
	}
	return errors.New("no browser opener available")
}
