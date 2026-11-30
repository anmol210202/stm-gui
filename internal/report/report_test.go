package report

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGenerateReport(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("STEAM_DIR", "")
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")

	logContent := "2026-11-28 12:00:00 [Info] Connecting with token a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4 for user test@example.com [U:1:12345678]\n"
	if err := os.WriteFile(filepath.Join(tempHome, ".SLSsteam.log"), []byte(logContent), 0644); err != nil {
		t.Fatal(err)
	}

	rep := GenerateReport("2.0.0")
	if !strings.Contains(rep, "stm Version: v2.0.0") {
		t.Error("expected report to contain version 2.0.0")
	}
	if !strings.Contains(rep, "## 1. Environment & Operating System") {
		t.Error("expected report to have section 1")
	}
	if !strings.Contains(rep, "AceSLS API Pipe:") {
		t.Error("expected AceSLS API pipe status in report")
	}
	if strings.Contains(strings.ToLower(rep), "cef") || strings.Contains(strings.ToLower(rep), "lumen") || strings.Contains(strings.ToLower(rep), "luatools") {
		t.Error("report must not reference CEF, Lumen, or LuaTools")
	}

	for _, secret := range []string{"a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4", "test@example.com", "[U:1:12345678]"} {
		if strings.Contains(rep, secret) {
			t.Errorf("expected %q to be sanitized", secret)
		}
	}
	if !strings.Contains(rep, "[REDACTED_32HEX]") {
		t.Error("expected [REDACTED_32HEX] placeholder in sanitized report")
	}

	outFile := filepath.Join(tempHome, "test-report.txt")
	if err := SaveReport(rep, outFile); err != nil {
		t.Fatalf("SaveReport failed: %v", err)
	}
	readBack, err := os.ReadFile(outFile)
	if err != nil || len(readBack) == 0 {
		t.Fatalf("failed to read back saved report: %v", err)
	}
}

func TestGenerateReportUsesXDGPaths(t *testing.T) {
	home := t.TempDir()
	data := filepath.Join(home, "xdg-data")
	cfg := filepath.Join(home, "xdg-config")
	t.Setenv("HOME", home)
	t.Setenv("STEAM_DIR", "")
	t.Setenv("XDG_DATA_HOME", data)
	t.Setenv("XDG_CONFIG_HOME", cfg)

	slsSo := filepath.Join(data, "SLSsteam", "SLSsteam.so")
	if err := os.MkdirAll(filepath.Dir(slsSo), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(slsSo, []byte("hook"), 0755); err != nil {
		t.Fatal(err)
	}
	crCfg := filepath.Join(cfg, "CloudRedirect", "config.json")
	if err := os.MkdirAll(filepath.Dir(crCfg), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(crCfg, []byte("{}"), 0644); err != nil {
		t.Fatal(err)
	}

	rep := GenerateReport("2.0.0")
	for _, want := range []string{slsSo, crCfg} {
		if !strings.Contains(rep, want) {
			t.Errorf("expected report to reference %s", want)
		}
	}
}

func TestPrintRecentLogs(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("XDG_CONFIG_HOME", "")
	if err := os.WriteFile(filepath.Join(tempHome, ".SLSsteam.log"), []byte("Sample log line\n"), 0644); err != nil {
		t.Fatal(err)
	}

	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	defer func() { os.Stdout = old }()

	PrintRecentLogs(10)
	_ = w.Close()
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	_ = r.Close()

	if !strings.Contains(string(out), "Sample log line") {
		t.Errorf("expected log line in output, got %q", string(out))
	}
}
