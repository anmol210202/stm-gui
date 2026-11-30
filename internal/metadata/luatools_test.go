package metadata

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseLuaToolsManifest(t *testing.T) {
	key := strings.Repeat("a", 64)
	content := `-- addappid(777, 1, "` + strings.Repeat("0", 64) + `")
addappid(620, 1, "` + key + `")
addappid(621, 1, "MISSING_KEY")
-- Portal 2 - DLC One (AppID: 999)
addappid(999)
setManifestid(621, "1234567890123456789", 1024)
addtoken(620, 987654321)
`

	manifest := parseLuaToolsManifest(620, content)
	if manifest.AppKey != key {
		t.Fatalf("unexpected app key: %q", manifest.AppKey)
	}
	if got := manifest.DepotKeys[620]; got != key {
		t.Fatalf("unexpected depot key for 620: %q", got)
	}
	if _, ok := manifest.DepotKeys[777]; ok {
		t.Fatal("commented-out depot key must be ignored")
	}
	if _, ok := manifest.DepotKeys[621]; ok {
		t.Fatal("placeholder depot key must be ignored")
	}
	if got := manifest.ManifestIDs[621]; got != "1234567890123456789" {
		t.Fatalf("unexpected manifest ID: %q", got)
	}
	if got := manifest.AppTokens[620]; got != "987654321" {
		t.Fatalf("unexpected app token: %q", got)
	}
	if len(manifest.ExtraAppIDs) != 1 || manifest.ExtraAppIDs[0] != 999 {
		t.Fatalf("unexpected extra app IDs: %v", manifest.ExtraAppIDs)
	}
	if got := manifest.ExtraAppNames[999]; got != "Portal 2 - DLC One" {
		t.Fatalf("unexpected extra app name: %q", got)
	}
}

func TestLuaToolsSessionAvailableFromEnv(t *testing.T) {
	t.Setenv("LUATOOLS_TOKEN", "token")
	if !LuaToolsSessionAvailable() {
		t.Fatal("expected lua.tools session to be available from LUATOOLS_TOKEN")
	}
}

func TestFetchLuaToolsManifestRetriesAndCaches(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("LUATOOLS_TOKEN", "token")

	oldClient := luaToolsHTTPClient
	oldSleep := luaToolsSleep
	t.Cleanup(func() {
		luaToolsHTTPClient = oldClient
		luaToolsSleep = oldSleep
	})
	luaToolsSleep = func(time.Duration) {}

	key := strings.Repeat("a", 64)
	script := `addappid(620, 1, "` + key + `")`
	calls := 0
	luaToolsHTTPClient = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		status := http.StatusTooManyRequests
		body := "rate limited"
		if calls == 2 {
			status = http.StatusOK
			body = script
		}
		return &http.Response{
			StatusCode: status,
			Body:       io.NopCloser(strings.NewReader(body)),
			Header:     make(http.Header),
			Request:    req,
		}, nil
	})}

	manifest, err := FetchLuaToolsManifest(620)
	if err != nil {
		t.Fatalf("FetchLuaToolsManifest failed: %v", err)
	}
	if calls != 2 || manifest.DepotKeys[620] != key {
		t.Fatalf("unexpected fetch result: calls=%d manifest=%+v", calls, manifest)
	}
	if _, err := os.Stat(manifestCachePath(620)); err != nil {
		t.Fatalf("expected lua.tools cache file: %v", err)
	}

	luaToolsHTTPClient = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		status := http.StatusTooManyRequests
		body := "rate limited"
		if req.URL.Host == "maniluahub.com" {
			status = http.StatusNotFound
			body = "missing"
		}
		return &http.Response{
			StatusCode: status,
			Body:       io.NopCloser(strings.NewReader(body)),
			Header:     make(http.Header),
			Request:    req,
		}, nil
	})}

	manifest, err = FetchLuaToolsManifest(620)
	if err != nil {
		t.Fatalf("cached FetchLuaToolsManifest failed: %v", err)
	}
	if manifest.DepotKeys[620] != key {
		t.Fatalf("unexpected cached manifest: %+v", manifest)
	}
}

func TestFetchLuaToolsManifestUsesCacheBeforeNetwork(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("LUATOOLS_TOKEN", "")

	oldClient := luaToolsHTTPClient
	t.Cleanup(func() { luaToolsHTTPClient = oldClient })

	key := strings.Repeat("d", 64)
	script := `addappid(620, 1, "` + key + `")`
	if err := os.MkdirAll(filepath.Dir(manifestCachePath(620)), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifestCachePath(620), []byte(script), 0644); err != nil {
		t.Fatal(err)
	}

	calls := 0
	luaToolsHTTPClient = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		return nil, fmt.Errorf("network should not be used")
	})}

	manifest, err := FetchLuaToolsManifest(620)
	if err != nil {
		t.Fatalf("FetchLuaToolsManifest failed: %v", err)
	}
	if calls != 0 {
		t.Fatalf("expected cached manifest without network calls, got %d", calls)
	}
	if manifest.DepotKeys[620] != key {
		t.Fatalf("unexpected cached manifest: %+v", manifest)
	}
}

func TestFetchLuaToolsManifestRefetchesStaleCache(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("LUATOOLS_TOKEN", "token")

	oldClient := luaToolsHTTPClient
	oldSleep := luaToolsSleep
	t.Cleanup(func() {
		luaToolsHTTPClient = oldClient
		luaToolsSleep = oldSleep
	})
	luaToolsSleep = func(time.Duration) {}

	oldKey := strings.Repeat("a", 64)
	newKey := strings.Repeat("b", 64)
	path := manifestCachePath(620)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`addappid(620, 1, "`+oldKey+`")`), 0644); err != nil {
		t.Fatal(err)
	}
	stale := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(path, stale, stale); err != nil {
		t.Fatal(err)
	}

	calls := 0
	luaToolsHTTPClient = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.Host != "lua.tools" {
			return nil, fmt.Errorf("unexpected request to %s", req.URL.Host)
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`addappid(620, 1, "` + newKey + `")`)),
			Header:     make(http.Header),
			Request:    req,
		}, nil
	})}

	manifest, err := FetchLuaToolsManifest(620)
	if err != nil {
		t.Fatalf("FetchLuaToolsManifest failed: %v", err)
	}
	if calls != 1 {
		t.Fatalf("expected stale cache to trigger one refetch, got %d calls", calls)
	}
	if manifest.DepotKeys[620] != newKey {
		t.Fatalf("expected refreshed manifest, got %q", manifest.DepotKeys[620])
	}
}

func TestFetchLuaToolsManifestNoCacheBypass(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("LUATOOLS_TOKEN", "token")
	t.Setenv("STM_LUATOOLS_NO_CACHE", "1")

	oldClient := luaToolsHTTPClient
	t.Cleanup(func() { luaToolsHTTPClient = oldClient })

	oldKey := strings.Repeat("a", 64)
	newKey := strings.Repeat("c", 64)
	path := manifestCachePath(620)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`addappid(620, 1, "`+oldKey+`")`), 0644); err != nil {
		t.Fatal(err)
	}

	calls := 0
	luaToolsHTTPClient = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`addappid(620, 1, "` + newKey + `")`)),
			Header:     make(http.Header),
			Request:    req,
		}, nil
	})}

	manifest, err := FetchLuaToolsManifest(620)
	if err != nil {
		t.Fatalf("FetchLuaToolsManifest failed: %v", err)
	}
	if calls != 1 {
		t.Fatalf("expected cache bypass to fetch, got %d calls", calls)
	}
	if manifest.DepotKeys[620] != newKey {
		t.Fatalf("expected refreshed manifest, got %q", manifest.DepotKeys[620])
	}
}

func TestFetchLuaToolsManifestUsesCommunityMirror(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("LUATOOLS_TOKEN", "token")

	oldClient := luaToolsHTTPClient
	oldSleep := luaToolsSleep
	t.Cleanup(func() {
		luaToolsHTTPClient = oldClient
		luaToolsSleep = oldSleep
	})
	luaToolsSleep = func(time.Duration) {}

	key := strings.Repeat("b", 64)
	script := `addappid(620, 1, "` + key + `")`
	communityCalls := 0
	luaToolsHTTPClient = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		status := http.StatusTooManyRequests
		body := "rate limited"
		if req.URL.Host == "maniluahub.com" {
			communityCalls++
			status = http.StatusOK
			body = script
		}
		return &http.Response{
			StatusCode: status,
			Body:       io.NopCloser(strings.NewReader(body)),
			Header:     make(http.Header),
			Request:    req,
		}, nil
	})}

	manifest, err := FetchLuaToolsManifest(620)
	if err != nil {
		t.Fatalf("FetchLuaToolsManifest failed: %v", err)
	}
	if communityCalls != 1 || manifest.DepotKeys[620] != key {
		t.Fatalf("unexpected mirror fallback: calls=%d manifest=%+v", communityCalls, manifest)
	}
}

func TestFetchLuaToolsManifestWorksWithoutSession(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmpHome, "config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmpHome, "data"))
	t.Setenv("LUATOOLS_TOKEN", "")

	oldClient := luaToolsHTTPClient
	t.Cleanup(func() { luaToolsHTTPClient = oldClient })

	key := strings.Repeat("c", 64)
	script := `addappid(620, 1, "` + key + `")`
	luaToolsCalls := 0
	communityCalls := 0
	luaToolsHTTPClient = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		status := http.StatusOK
		body := script
		if req.URL.Host == "lua.tools" {
			luaToolsCalls++
			status = http.StatusUnauthorized
			body = "unauthorized"
		} else {
			communityCalls++
		}
		return &http.Response{
			StatusCode: status,
			Body:       io.NopCloser(strings.NewReader(body)),
			Header:     make(http.Header),
			Request:    req,
		}, nil
	})}

	manifest, err := FetchLuaToolsManifest(620)
	if err != nil {
		t.Fatalf("FetchLuaToolsManifest failed: %v", err)
	}
	if luaToolsCalls != 0 || communityCalls != 1 || manifest.DepotKeys[620] != key {
		t.Fatalf("unexpected no-session fallback: lua=%d community=%d manifest=%+v", luaToolsCalls, communityCalls, manifest)
	}
}

func TestFetchLuaToolsManifestUsesStaleWhenBudgetExhausted(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("LUATOOLS_TOKEN", "token")

	oldClient := luaToolsHTTPClient
	t.Cleanup(func() { luaToolsHTTPClient = oldClient })

	key := strings.Repeat("a", 64)
	path := manifestCachePath(620)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`addappid(620, 1, "`+key+`")`), 0644); err != nil {
		t.Fatal(err)
	}
	stale := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(path, stale, stale); err != nil {
		t.Fatal(err)
	}
	writeRefreshBudget(t, map[string]int{providerLuaTools: DailyRefreshLimit})

	luaToolsCalls := 0
	communityCalls := 0
	luaToolsHTTPClient = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		status := http.StatusInternalServerError
		body := "unexpected request"
		if req.URL.Host == "lua.tools" {
			luaToolsCalls++
		} else {
			communityCalls++
			status = http.StatusNotFound
			body = "missing"
		}
		return &http.Response{
			StatusCode: status,
			Body:       io.NopCloser(strings.NewReader(body)),
			Header:     make(http.Header),
			Request:    req,
		}, nil
	})}

	manifest, err := FetchLuaToolsManifest(620)
	if err != nil {
		t.Fatalf("FetchLuaToolsManifest failed: %v", err)
	}
	if !manifest.Stale || !strings.Contains(manifest.Warning, "budget exhausted") {
		t.Fatalf("expected stale budget warning, got %+v", manifest)
	}
	if manifest.DepotKeys[620] != key {
		t.Fatalf("unexpected stale manifest: %+v", manifest)
	}
	if luaToolsCalls != 0 || communityCalls != 1 {
		t.Fatalf("unexpected calls: lua=%d community=%d", luaToolsCalls, communityCalls)
	}
}

func TestFetchLuaToolsManifestUsesStaleOnRateLimit(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("LUATOOLS_TOKEN", "token")

	oldClient := luaToolsHTTPClient
	oldSleep := luaToolsSleep
	t.Cleanup(func() {
		luaToolsHTTPClient = oldClient
		luaToolsSleep = oldSleep
	})
	luaToolsSleep = func(time.Duration) {}

	key := strings.Repeat("b", 64)
	path := manifestCachePath(620)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`addappid(620, 1, "`+key+`")`), 0644); err != nil {
		t.Fatal(err)
	}
	stale := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(path, stale, stale); err != nil {
		t.Fatal(err)
	}

	luaToolsCalls := 0
	luaToolsHTTPClient = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		status := http.StatusTooManyRequests
		body := "rate limited"
		if req.URL.Host == "maniluahub.com" {
			status = http.StatusNotFound
			body = "missing"
		} else {
			luaToolsCalls++
		}
		return &http.Response{
			StatusCode: status,
			Body:       io.NopCloser(strings.NewReader(body)),
			Header:     make(http.Header),
			Request:    req,
		}, nil
	})}

	manifest, err := FetchLuaToolsManifest(620)
	if err != nil {
		t.Fatalf("FetchLuaToolsManifest failed: %v", err)
	}
	if !manifest.Stale || !strings.Contains(manifest.Warning, "stale lua.tools cache") {
		t.Fatalf("expected stale rate-limit warning, got %+v", manifest)
	}
	if manifest.DepotKeys[620] != key {
		t.Fatalf("unexpected stale manifest: %+v", manifest)
	}
	if luaToolsCalls != 3 {
		t.Fatalf("expected three lua.tools attempts, got %d", luaToolsCalls)
	}
}

func TestFetchLuaToolsManifestIgnoringBudget(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("LUATOOLS_TOKEN", "token")

	oldClient := luaToolsHTTPClient
	t.Cleanup(func() { luaToolsHTTPClient = oldClient })

	oldKey := strings.Repeat("a", 64)
	freshKey := strings.Repeat("c", 64)
	path := manifestCachePath(620)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`addappid(620, 1, "`+oldKey+`")`), 0644); err != nil {
		t.Fatal(err)
	}
	stale := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(path, stale, stale); err != nil {
		t.Fatal(err)
	}
	writeRefreshBudget(t, map[string]int{providerLuaTools: DailyRefreshLimit})

	luaToolsCalls := 0
	luaToolsHTTPClient = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		status := http.StatusOK
		body := `addappid(620, 1, "` + freshKey + `")`
		if req.URL.Host == "lua.tools" {
			luaToolsCalls++
		} else {
			status = http.StatusNotFound
			body = "missing"
		}
		return &http.Response{
			StatusCode: status,
			Body:       io.NopCloser(strings.NewReader(body)),
			Header:     make(http.Header),
			Request:    req,
		}, nil
	})}

	manifest, err := FetchLuaToolsManifestIgnoringBudget(620)
	if err != nil {
		t.Fatalf("FetchLuaToolsManifestIgnoringBudget failed: %v", err)
	}
	if manifest.Stale || manifest.Warning != "" {
		t.Fatalf("expected fresh manifest, got %+v", manifest)
	}
	if manifest.DepotKeys[620] != freshKey {
		t.Fatalf("unexpected manifest: %+v", manifest)
	}
	if luaToolsCalls != 1 {
		t.Fatalf("expected one lua.tools request, got %d", luaToolsCalls)
	}
	if counts := RefreshBudgetCounts(); counts[providerLuaTools] != DailyRefreshLimit {
		t.Fatalf("ignoring budget should not change counts: %+v", counts)
	}
}
