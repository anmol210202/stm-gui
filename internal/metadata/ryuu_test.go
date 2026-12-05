package metadata

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFetchRyuuManifestCachesResponse(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("RYUU_AUTH_KEY", "test-auth-key")
	t.Setenv("STM_RYUU_NO_CACHE", "")

	const keyHex = "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789"
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.Header.Get("X-Auth-Key") != "test-auth-key" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/api/download/620" || r.URL.Query().Get("file_type") != "lua" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprintf(w, "addappid(621, 1, %q)\nsetManifestid(621, \"1234567890\")\n", keyHex)
	}))
	defer server.Close()

	origBase := ryuuBaseURL
	origClient := httpClient
	t.Cleanup(func() {
		ryuuBaseURL = origBase
		httpClient = origClient
	})
	ryuuBaseURL = server.URL
	httpClient = server.Client()

	manifest, err := FetchRyuuManifest(620)
	if err != nil {
		t.Fatalf("FetchRyuuManifest failed: %v", err)
	}
	if manifest.DepotKeys[621] != keyHex {
		t.Fatalf("unexpected depot key: %q", manifest.DepotKeys[621])
	}
	if manifest.ManifestIDs[621] != "1234567890" {
		t.Fatalf("unexpected manifest: %q", manifest.ManifestIDs[621])
	}

	cached, err := FetchRyuuManifest(620)
	if err != nil {
		t.Fatalf("cached FetchRyuuManifest failed: %v", err)
	}
	if cached.DepotKeys[621] != keyHex || cached.ManifestIDs[621] != "1234567890" {
		t.Fatalf("unexpected cached manifest: %+v", cached)
	}
	if requests != 1 {
		t.Fatalf("expected cache to avoid a second Ryuu request, got %d", requests)
	}
}

func TestFetchRyuuManifestRejectsUnauthorized(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("RYUU_AUTH_KEY", "bad-key")
	t.Setenv("STM_RYUU_NO_CACHE", "")

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
	}))
	defer server.Close()

	origBase := ryuuBaseURL
	origClient := httpClient
	t.Cleanup(func() {
		ryuuBaseURL = origBase
		httpClient = origClient
	})
	ryuuBaseURL = server.URL
	httpClient = server.Client()

	if _, err := FetchRyuuManifest(620); err == nil || !strings.Contains(err.Error(), "unauthorized") {
		t.Fatalf("expected unauthorized error, got %v", err)
	}
}
