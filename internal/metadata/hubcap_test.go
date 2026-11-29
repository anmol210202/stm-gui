package metadata

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestFetchHubcapPackage(t *testing.T) {
	const keyHex = "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789"
	t.Setenv("HOME", t.TempDir())

	requests := 0
	var archive bytes.Buffer
	zw := zip.NewWriter(&archive)
	lua, err := zw.Create("620.lua")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fmt.Fprintf(lua, "addappid(620, 1, %q)\naddappid(621, 1, %q)\nsetManifestid(621, \"1234567890\", 1024)\n", keyHex, keyHex); err != nil {
		t.Fatal(err)
	}
	manifest, err := zw.Create("621_1234567890.manifest")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := manifest.Write([]byte("manifest-bytes")); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.Header.Get("Authorization") != "Bearer test_key" {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/v1/status/620":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintln(w, `{"status":"available","manifest_file_exists":true}`)
		case "/api/v1/manifest/620":
			w.Header().Set("Content-Type", "application/zip")
			_, _ = w.Write(archive.Bytes())
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	origBase := HubcapBaseURL
	origClient := httpClient
	t.Cleanup(func() {
		HubcapBaseURL = origBase
		httpClient = origClient
	})
	HubcapBaseURL = server.URL + "/api/v1"
	httpClient = server.Client()

	pkg, err := FetchHubcapPackage(620, "test_key")
	if err != nil {
		t.Fatalf("FetchHubcapPackage failed: %v", err)
	}
	if pkg.DepotKeys[621] != keyHex {
		t.Fatalf("unexpected depot key: %q", pkg.DepotKeys[621])
	}
	if pkg.ManifestIDs[621] != "1234567890" {
		t.Fatalf("unexpected manifest ID: %q", pkg.ManifestIDs[621])
	}
	if got := string(pkg.ManifestFiles[621]); got != "manifest-bytes" {
		t.Fatalf("unexpected manifest bytes: %q", got)
	}

	cached, err := FetchHubcapPackage(620, "test_key")
	if err != nil {
		t.Fatalf("cached FetchHubcapPackage failed: %v", err)
	}
	if cached.ManifestIDs[621] != "1234567890" || string(cached.ManifestFiles[621]) != "manifest-bytes" {
		t.Fatalf("unexpected cached package: %+v", cached)
	}
	if requests != 2 {
		t.Fatalf("expected cache to avoid a second Hubcap round trip, got %d requests", requests)
	}
}

func TestFetchHubcapPackageSkipsMissingManifest(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.URL.Path != "/api/v1/status/620" {
			t.Errorf("unexpected request path %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintln(w, `{"status":"unavailable","manifest_file_exists":false}`)
	}))
	defer server.Close()

	origBase := HubcapBaseURL
	origClient := httpClient
	t.Cleanup(func() {
		HubcapBaseURL = origBase
		httpClient = origClient
	})
	HubcapBaseURL = server.URL + "/api/v1"
	httpClient = server.Client()

	pkg, err := FetchHubcapPackage(620, "test_key")
	if err != nil {
		t.Fatalf("FetchHubcapPackage failed: %v", err)
	}
	if len(pkg.DepotKeys) != 0 || len(pkg.ManifestIDs) != 0 {
		t.Fatalf("expected empty package, got %+v", pkg)
	}
	if requests != 1 {
		t.Fatalf("expected only status request, got %d requests", requests)
	}
}

func TestFetchHubcapPackageRefetchesStaleCache(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintln(w, `{"status":"unavailable","manifest_file_exists":false}`)
	}))
	defer server.Close()

	origBase := HubcapBaseURL
	origClient := httpClient
	t.Cleanup(func() {
		HubcapBaseURL = origBase
		httpClient = origClient
	})
	HubcapBaseURL = server.URL + "/api/v1"
	httpClient = server.Client()

	if _, err := FetchHubcapPackage(620, "test_key"); err != nil {
		t.Fatalf("FetchHubcapPackage failed: %v", err)
	}
	if requests != 1 {
		t.Fatalf("expected one initial request, got %d", requests)
	}

	cachePath := hubcapCachePath(620, "test_key")
	data, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatal(err)
	}
	var entry hubcapCacheEntry
	if err := json.Unmarshal(data, &entry); err != nil {
		t.Fatal(err)
	}
	entry.FetchedAt = time.Now().Add(-48 * time.Hour).Unix()
	data, err = json.Marshal(entry)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cachePath, data, 0600); err != nil {
		t.Fatal(err)
	}

	if _, err := FetchHubcapPackage(620, "test_key"); err != nil {
		t.Fatalf("cached FetchHubcapPackage failed: %v", err)
	}
	if requests != 2 {
		t.Fatalf("expected stale cache to trigger a refetch, got %d requests", requests)
	}
}

func TestHubcapKeyNeverAppearsInErrors(t *testing.T) {
	const key = "smm_supersecretkey"
	t.Setenv("HOME", t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
	}))
	defer server.Close()

	origBase := HubcapBaseURL
	origClient := httpClient
	t.Cleanup(func() {
		HubcapBaseURL = origBase
		httpClient = origClient
	})
	HubcapBaseURL = server.URL + "/api/v1"
	httpClient = server.Client()

	_, err := FetchHubcapPackage(620, key)
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), key) {
		t.Fatalf("error leaked Hubcap key: %s", err.Error())
	}
}
