package metadata

import (
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestResolveAppNameFromAppInfo(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("HOME", tmpDir)
	t.Setenv("STEAM_DIR", tmpDir)
	t.Setenv("XDG_DATA_HOME", "")
	writeTestAppInfo(t, tmpDir, map[int]string{
		2441600: `Phantom Liberty: Quadra "Vigilante" Pre-Order Bonus`,
	})

	if got := ResolveAppNameFromAppInfo(2441600); got != `Phantom Liberty: Quadra "Vigilante" Pre-Order Bonus` {
		t.Fatalf("unexpected name: %q", got)
	}
	if got := ResolveAppNameFromAppInfo(1091500); got != "" {
		t.Fatalf("unexpected name for missing app: %q", got)
	}
}

func TestResolveAppNameFromAppInfoUsesXDGDataHome(t *testing.T) {
	home := t.TempDir()
	data := filepath.Join(home, "xdg-data")
	t.Setenv("HOME", home)
	t.Setenv("STEAM_DIR", "")
	t.Setenv("XDG_DATA_HOME", data)

	writeTestAppInfo(t, filepath.Join(data, "Steam"), map[int]string{2441600: "XDG Game"})
	if got := ResolveAppNameFromAppInfo(2441600); got != "XDG Game" {
		t.Fatalf("unexpected name: %q", got)
	}
}

func TestFetchAppDetailsFallsBackToAppInfo(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"2441600":{"success":false}}`))
	}))
	defer server.Close()

	oldClient := httpClient
	t.Cleanup(func() { httpClient = oldClient })
	httpClient = server.Client()
	httpClient.Transport = &mockTransport{targetURL: server.URL}

	tmpDir := t.TempDir()
	t.Setenv("HOME", tmpDir)
	t.Setenv("STEAM_DIR", tmpDir)
	t.Setenv("XDG_DATA_HOME", "")
	writeTestAppInfo(t, tmpDir, map[int]string{
		2441600: `Phantom Liberty: Quadra "Vigilante" Pre-Order Bonus`,
	})

	details, err := FetchAppDetails(2441600)
	if err != nil {
		t.Fatalf("FetchAppDetails failed: %v", err)
	}
	want := `Phantom Liberty: Quadra "Vigilante" Pre-Order Bonus`
	if details.AppID != 2441600 || details.Name != want {
		t.Fatalf("unexpected app details: %+v", details)
	}
}

func writeTestAppInfo(t *testing.T, steamDir string, names map[int]string) {
	t.Helper()

	var file []byte
	file = append(file, make([]byte, 16)...)
	binary.LittleEndian.PutUint32(file, appInfoMagicV41)
	binary.LittleEndian.PutUint32(file[4:], 1)

	for appID, name := range names {
		payload := buildTestAppInfoPayload(appID, name)
		record := make([]byte, 8+60+len(payload))
		binary.LittleEndian.PutUint32(record, uint32(appID))
		binary.LittleEndian.PutUint32(record[4:], uint32(60+len(payload)))
		copy(record[8+60:], payload)
		file = append(file, record...)
	}

	tableOffset := len(file)
	binary.LittleEndian.PutUint64(file[8:16], uint64(tableOffset))

	table := []string{"appinfo", "appid", "public_only", "common", "name"}
	tableBytes := make([]byte, 4)
	binary.LittleEndian.PutUint32(tableBytes, uint32(len(table)))
	for _, value := range table {
		tableBytes = append(tableBytes, []byte(value)...)
		tableBytes = append(tableBytes, 0)
	}
	file = append(file, tableBytes...)

	appCache := filepath.Join(steamDir, "appcache")
	if err := os.MkdirAll(appCache, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appCache, "appinfo.vdf"), file, 0644); err != nil {
		t.Fatal(err)
	}
}

func buildTestAppInfoPayload(appID int, name string) []byte {
	payload := []byte{
		0x00, 0x00, 0x00, 0x00, 0x00,
		0x02, 0x01, 0x00, 0x00, 0x00,
	}
	payload = append(payload, make([]byte, 4)...)
	binary.LittleEndian.PutUint32(payload[len(payload)-4:], uint32(appID))
	payload = append(payload, 0x00, 0x03, 0x00, 0x00, 0x00)
	payload = append(payload, 0x01, 0x04, 0x00, 0x00, 0x00)
	payload = append(payload, []byte(name)...)
	payload = append(payload, 0x00, 0x08, 0x08, 0x08)
	return payload
}
