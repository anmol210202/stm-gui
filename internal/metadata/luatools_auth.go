package metadata

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"stm/internal/config"
)

const (
	luaToolsOAuthCallbackURL  = "http://localhost:53789/callback"
	luaToolsOAuthCallbackHost = "127.0.0.1"
	luaToolsOAuthCallbackPort = "53789"
)

var (
	luaToolsAuthorizeEndpoint  = "https://db.lua.tools/auth/v1/authorize"
	luaToolsPKCEEndpoint       = "https://db.lua.tools/auth/v1/token?grant_type=pkce"
	luaToolsCodeRedeemEndpoint = "https://lua.tools/api/auth/code/redeem"
	luaToolsVerifyEndpoint     = "https://db.lua.tools/auth/v1/verify"

	errLuaToolsCallbackIgnored = errors.New("lua.tools callback ignored")
)

type luaToolsHTTPError struct {
	StatusCode int
	Message    string
}

func (e *luaToolsHTTPError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("HTTP %d: %s", e.StatusCode, e.Message)
	}
	return fmt.Sprintf("HTTP %d", e.StatusCode)
}

// LuaToolsOAuthLogin tracks an in-progress Discord PKCE sign-in.
type LuaToolsOAuthLogin struct {
	AuthorizeURL string

	listener net.Listener
	verifier string
}

// StartLuaToolsOAuthLogin opens the local callback listener and returns the
// Discord authorization URL that should be opened in the user's browser.
func StartLuaToolsOAuthLogin() (*LuaToolsOAuthLogin, error) {
	return startLuaToolsOAuthLoginOn(net.JoinHostPort(luaToolsOAuthCallbackHost, luaToolsOAuthCallbackPort))
}

func startLuaToolsOAuthLoginOn(addr string) (*LuaToolsOAuthLogin, error) {
	verifier, err := luaToolsCodeVerifier()
	if err != nil {
		return nil, fmt.Errorf("creating lua.tools login verifier: %w", err)
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("listening for lua.tools Discord callback on %s: %w", addr, err)
	}

	challengeSum := sha256.Sum256([]byte(verifier))
	authorizeURL := luaToolsAuthorizeEndpoint + "?" + url.Values{
		"provider":              {"discord"},
		"redirect_to":           {luaToolsOAuthCallbackURL},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(challengeSum[:])},
		"code_challenge_method": {"s256"},
	}.Encode()

	return &LuaToolsOAuthLogin{
		AuthorizeURL: authorizeURL,
		listener:     listener,
		verifier:     verifier,
	}, nil
}

// Close stops the local callback listener.
func (l *LuaToolsOAuthLogin) Close() error {
	if l == nil || l.listener == nil {
		return nil
	}
	return l.listener.Close()
}

// Wait waits for the Discord callback and exchanges the authorization code for
// a lua.tools session. It stops waiting when ctx is canceled.
func (l *LuaToolsOAuthLogin) Wait(ctx context.Context) (*LuaToolsSession, error) {
	if l == nil || l.listener == nil {
		return nil, fmt.Errorf("lua.tools login is not active")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	defer l.listener.Close()

	type callbackResult struct {
		code string
		err  error
	}
	resultCh := make(chan callbackResult, 1)

	go func() {
		for {
			conn, err := l.listener.Accept()
			if err != nil {
				resultCh <- callbackResult{err: fmt.Errorf("waiting for lua.tools callback: %w", err)}
				return
			}
			code, err := readLuaToolsCallback(conn)
			if errors.Is(err, errLuaToolsCallbackIgnored) {
				continue
			}
			if err != nil {
				resultCh <- callbackResult{err: err}
				return
			}
			resultCh <- callbackResult{code: code}
			return
		}
	}()

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case result := <-resultCh:
		if result.err != nil {
			return nil, result.err
		}
		return exchangeLuaToolsPKCE(result.code, l.verifier)
	}
}

// SignInLuaToolsWithCode redeems a six-character code from the lua.tools
// Discord bot and exchanges it for a lua.tools session.
func SignInLuaToolsWithCode(code string) (*LuaToolsSession, error) {
	code = strings.ToUpper(strings.TrimSpace(code))
	if utf8.RuneCountInString(code) != 6 {
		return nil, fmt.Errorf("login code must be six characters")
	}

	var redeemed struct {
		Token string `json:"token"`
	}
	status, err := luaToolsPostJSON(luaToolsCodeRedeemEndpoint, map[string]string{"code": code}, "", &redeemed)
	if err != nil {
		detail := luaToolsErrorDetail(err)
		switch status {
		case http.StatusBadRequest, http.StatusNotFound:
			if detail != "" {
				return nil, fmt.Errorf("invalid lua.tools login code: %s", detail)
			}
			return nil, fmt.Errorf("invalid lua.tools login code")
		case http.StatusGone:
			if detail != "" {
				return nil, fmt.Errorf("lua.tools login code expired or was already used: %s", detail)
			}
			return nil, fmt.Errorf("lua.tools login code expired or was already used")
		default:
			return nil, fmt.Errorf("redeeming lua.tools login code failed: %w", err)
		}
	}
	if redeemed.Token == "" {
		return nil, fmt.Errorf("lua.tools login code returned an empty session token")
	}

	var verified struct {
		LuaToolsSession
		Session *LuaToolsSession `json:"session"`
	}
	if _, err := luaToolsPostJSON(luaToolsVerifyEndpoint, map[string]string{
		"type":       "magiclink",
		"token_hash": redeemed.Token,
	}, luaToolsAnonKey, &verified); err != nil {
		return nil, fmt.Errorf("verifying lua.tools login code failed: %w", err)
	}

	session := &verified.LuaToolsSession
	if verified.Session != nil {
		session = verified.Session
	}
	if err := normalizeLuaToolsSession(session); err != nil {
		return nil, err
	}
	return session, nil
}

// SaveLuaToolsSession persists a session obtained through Discord sign-in.
func SaveLuaToolsSession(session *LuaToolsSession) error {
	if err := normalizeLuaToolsSession(session); err != nil {
		return err
	}
	return config.SetLuaToolsSession(session.AccessToken, session.RefreshToken, session.ExpiresAt)
}

func normalizeLuaToolsSession(session *LuaToolsSession) error {
	if session == nil || strings.TrimSpace(session.AccessToken) == "" {
		return fmt.Errorf("lua.tools login returned no access token")
	}
	if strings.TrimSpace(session.RefreshToken) == "" {
		return fmt.Errorf("lua.tools login returned no refresh token")
	}
	if session.ExpiresAt <= 0 && session.ExpiresIn > 0 {
		session.ExpiresAt = time.Now().Add(time.Duration(session.ExpiresIn) * time.Second).Unix()
	}
	return nil
}

func exchangeLuaToolsPKCE(code, verifier string) (*LuaToolsSession, error) {
	var session LuaToolsSession
	if _, err := luaToolsPostJSON(luaToolsPKCEEndpoint, map[string]string{
		"auth_code":     code,
		"code_verifier": verifier,
	}, luaToolsAnonKey, &session); err != nil {
		return nil, fmt.Errorf("exchanging lua.tools login code failed: %w", err)
	}
	if err := normalizeLuaToolsSession(&session); err != nil {
		return nil, err
	}
	return &session, nil
}

func luaToolsCodeVerifier() (string, error) {
	buf := make([]byte, 48)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func readLuaToolsCallback(conn net.Conn) (string, error) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))

	req, err := http.ReadRequest(bufio.NewReader(conn))
	if err != nil {
		writeLuaToolsCallback(conn, http.StatusBadRequest, "Invalid callback", "Invalid callback request.")
		return "", fmt.Errorf("reading lua.tools callback: %w", err)
	}
	query := req.URL.Query()
	if code := strings.TrimSpace(query.Get("code")); code != "" {
		writeLuaToolsCallback(conn, http.StatusOK, "Signed in", "You can close this tab and return to stm.")
		return code, nil
	}
	if description := strings.TrimSpace(query.Get("error_description")); description != "" {
		writeLuaToolsCallback(conn, http.StatusBadRequest, "Sign-in failed", description)
		return "", fmt.Errorf("discord authorization failed: %s", description)
	}
	if failure := strings.TrimSpace(query.Get("error")); failure != "" {
		writeLuaToolsCallback(conn, http.StatusBadRequest, "Sign-in failed", failure)
		return "", fmt.Errorf("discord authorization failed: %s", failure)
	}
	writeLuaToolsCallback(conn, http.StatusNotFound, "Not found", "Ignored request.")
	return "", errLuaToolsCallbackIgnored
}

func writeLuaToolsCallback(conn net.Conn, status int, title, message string) {
	body := []byte("<html><body><h1>" + html.EscapeString(title) + "</h1><p>" + html.EscapeString(message) + "</p></body></html>")
	reason := http.StatusText(status)
	if reason == "" {
		reason = "Unknown"
	}
	_, _ = io.WriteString(conn, "HTTP/1.1 "+strconv.Itoa(status)+" "+reason+"\r\n"+
		"Content-Type: text/html; charset=utf-8\r\n"+
		"Content-Length: "+strconv.Itoa(len(body))+"\r\n"+
		"Connection: close\r\n\r\n")
	_, _ = conn.Write(body)
}

func luaToolsPostJSON(endpoint string, payload any, apiKey string, out any) (int, error) {
	data, err := json.Marshal(payload)
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(data))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	if apiKey != "" {
		req.Header.Set("apikey", apiKey)
	}

	resp, err := luaToolsHTTPClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	response, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return resp.StatusCode, fmt.Errorf("reading response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp.StatusCode, &luaToolsHTTPError{StatusCode: resp.StatusCode, Message: luaToolsErrorMessage(response)}
	}
	if out != nil && len(response) > 0 {
		if err := json.Unmarshal(response, out); err != nil {
			return resp.StatusCode, fmt.Errorf("parsing response: %w", err)
		}
	}
	return resp.StatusCode, nil
}

func luaToolsErrorDetail(err error) string {
	var httpErr *luaToolsHTTPError
	if errors.As(err, &httpErr) {
		return httpErr.Message
	}
	return ""
}

func luaToolsErrorMessage(response []byte) string {
	var fields map[string]any
	if err := json.Unmarshal(response, &fields); err == nil {
		for _, key := range []string{"msg", "message", "error_description", "error", "error_code"} {
			if value, ok := fields[key].(string); ok {
				if message := strings.TrimSpace(value); message != "" {
					return truncateLuaToolsMessage(message)
				}
			}
		}
	}
	return truncateLuaToolsMessage(strings.TrimSpace(string(response)))
}

func truncateLuaToolsMessage(message string) string {
	const limit = 300
	message = strings.Join(strings.Fields(message), " ")
	if len(message) > limit {
		return message[:limit] + "..."
	}
	return message
}
