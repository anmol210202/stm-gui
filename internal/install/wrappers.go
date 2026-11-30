package install

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"stm/internal/paths"
	"stm/internal/steam"
	"stm/internal/wrapper"
)

var findRealSteamBinary = steam.FindRealSteamBinary

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

func writeOfficialWrapper(slsDir, realSteam string) error {
	pathDir := filepath.Join(slsDir, "path")
	if err := os.MkdirAll(pathDir, 0755); err != nil {
		return err
	}

	content := fmt.Sprintf("#!/bin/sh\n%s\nLD_AUDIT=\"$STM_DATA_HOME/SLSsteam/SLSsteam.so\" exec %s \"$@\"\n", wrapper.XDGRuntimeSetup, shellQuote(realSteam))
	tmpPath := filepath.Join(pathDir, "steam.stm.tmp")
	if err := os.WriteFile(tmpPath, []byte(content), 0755); err != nil {
		return err
	}
	if err := os.Chmod(tmpPath, 0755); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, filepath.Join(pathDir, "steam")); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

// EnsureOfficialSLSWrappers replaces stale wrappers with the upstream AceSLS launch form.
func EnsureOfficialSLSWrappers(home string) error {
	realSteam, err := findRealSteamBinary("")
	if err != nil {
		return err
	}
	return writeOfficialWrapper(paths.SLSsteamInstallDir(), realSteam)
}

// VerifyOfficialSLSWrapper checks that path/steam only performs the upstream LD_AUDIT handoff.
func VerifyOfficialSLSWrapper(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	content := string(data)
	for _, required := range []string{"LD_AUDIT=", "SLSsteam.so", "exec", `"$@"`} {
		if !strings.Contains(content, required) {
			return fmt.Errorf("official wrapper is missing %q", required)
		}
	}
	for _, legacy := range []string{"slsteam-moon", "Lumen", "pattern-refresh", "PlayNotOwnedGames", "_STM_WRAPPER_ACTIVE"} {
		if strings.Contains(content, legacy) {
			return fmt.Errorf("legacy wrapper marker %q found", legacy)
		}
	}
	return nil
}
