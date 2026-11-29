package metadata

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"stm/internal/config"
)

func isolateLuaToolsAuthState(t *testing.T) {
	t.Helper()
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, ".local/share"))
	t.Setenv("LUATOOLS_TOKEN", "")
}

func TestLuaToolsPKCELoginExchangesCallbackCode(t *testing.T) {
	isolateLuaToolsAuthState(t)

	oldEndpoint := luaToolsPKCEEndpoint
	t.Cleanup(func() { luaToolsPKCEEndpoint = oldEndpoint })

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode pkce exchange: %v", err)
		}
		if body["auth_code"] != "discord-code" || body["code_verifier"] == "" {
			t.Errorf("unexpected pkce exchange body: %+v", body)
		}
		if got := r.Header.Get("apikey"); got != luaToolsAnonKey {
			t.Errorf("unexpected apikey header: %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token":  "discord-access",
			"refresh_token": "discord-refresh",
			"expires_in":    3600,
		})
	}))
	defer server.Close()
	luaToolsPKCEEndpoint = server.URL + "/token"

	login, err := startLuaToolsOAuthLoginOn("127.0.0.1:0")
	if err != nil {
		t.Fatalf("start lua.tools login: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	callbackErr := make(chan error, 1)
	go func() {
		resp, err := http.Get("http://" + login.listener.Addr().String() + "/callback?code=discord-code")
		if err != nil {
			callbackErr <- err
			return
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		callbackErr <- nil
	}()

	session, err := login.Wait(ctx)
	if err != nil {
		t.Fatalf("wait for lua.tools login: %v", err)
	}
	if err := <-callbackErr; err != nil {
		t.Fatalf("callback request: %v", err)
	}
	if err := SaveLuaToolsSession(session); err != nil {
		t.Fatalf("save lua.tools session: %v", err)
	}
	token, refresh, expiresAt := config.GetLuaToolsSession()
	if token != "discord-access" || refresh != "discord-refresh" || expiresAt <= time.Now().Unix() {
		t.Fatalf("unexpected saved session: token=%q refresh=%q expiresAt=%d", token, refresh, expiresAt)
	}
}

func TestLuaToolsCodeLoginRedeemsAndVerifies(t *testing.T) {
	isolateLuaToolsAuthState(t)

	oldRedeem := luaToolsCodeRedeemEndpoint
	oldVerify := luaToolsVerifyEndpoint
	t.Cleanup(func() {
		luaToolsCodeRedeemEndpoint = oldRedeem
		luaToolsVerifyEndpoint = oldVerify
	})

	redeem := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode redeem request: %v", err)
		}
		if body["code"] != "A1B2C3" {
			t.Errorf("unexpected redeem code: %q", body["code"])
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"token":"magic-token"}`)
	}))
	defer redeem.Close()
	verify := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode verify request: %v", err)
		}
		if body["type"] != "magiclink" || body["token_hash"] != "magic-token" {
			t.Errorf("unexpected verify body: %+v", body)
		}
		if got := r.Header.Get("apikey"); got != luaToolsAnonKey {
			t.Errorf("unexpected apikey header: %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"access_token":"code-access","refresh_token":"code-refresh","expires_in":1800}`)
	}))
	defer verify.Close()
	luaToolsCodeRedeemEndpoint = redeem.URL
	luaToolsVerifyEndpoint = verify.URL

	session, err := SignInLuaToolsWithCode("a1b2c3")
	if err != nil {
		t.Fatalf("sign in with code: %v", err)
	}
	if err := SaveLuaToolsSession(session); err != nil {
		t.Fatalf("save lua.tools session: %v", err)
	}
	token, refresh, _ := config.GetLuaToolsSession()
	if token != "code-access" || refresh != "code-refresh" {
		t.Fatalf("unexpected saved session: token=%q refresh=%q", token, refresh)
	}

	if _, err := SignInLuaToolsWithCode("bad"); err == nil {
		t.Fatal("expected malformed connect code to fail")
	}
}

func TestLuaToolsCodeLoginAcceptsAnySixCharacters(t *testing.T) {
	isolateLuaToolsAuthState(t)

	oldRedeem := luaToolsCodeRedeemEndpoint
	oldVerify := luaToolsVerifyEndpoint
	t.Cleanup(func() {
		luaToolsCodeRedeemEndpoint = oldRedeem
		luaToolsVerifyEndpoint = oldVerify
	})

	redeem := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode redeem request: %v", err)
		}
		if body["code"] != "A1-B2#" {
			t.Errorf("unexpected redeem code: %q", body["code"])
		}
		_, _ = io.WriteString(w, `{"token":"magic-token"}`)
	}))
	defer redeem.Close()
	verify := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"access_token":"code-access","refresh_token":"code-refresh","expires_in":1800}`)
	}))
	defer verify.Close()
	luaToolsCodeRedeemEndpoint = redeem.URL
	luaToolsVerifyEndpoint = verify.URL

	if _, err := SignInLuaToolsWithCode("a1-b2#"); err != nil {
		t.Fatalf("sign in with six-character code: %v", err)
	}
}

func TestLuaToolsCodeLoginSurfacesRedeemError(t *testing.T) {
	isolateLuaToolsAuthState(t)
	oldRedeem := luaToolsCodeRedeemEndpoint
	t.Cleanup(func() { luaToolsCodeRedeemEndpoint = oldRedeem })

	redeem := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"error":"Invalid code"}`)
	}))
	defer redeem.Close()
	luaToolsCodeRedeemEndpoint = redeem.URL

	_, err := SignInLuaToolsWithCode("AAAAAA")
	if err == nil {
		t.Fatal("expected redeem error")
	}
	if !strings.Contains(err.Error(), "Invalid code") {
		t.Fatalf("expected redeem detail in error, got %q", err)
	}
}
