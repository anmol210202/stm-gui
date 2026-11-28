package install

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"

	"stm/internal/steam"
)

func fileSHA256(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

// VerifyAceSLSHook rejects legacy moon hooks and accepts only the official AceSLS build.
func VerifyAceSLSHook(path string) error {
	class, err := steam.DetectElfClass(path)
	if err != nil {
		return fmt.Errorf("not a valid ELF hook: %w", err)
	}
	if class != 64 {
		return fmt.Errorf("expected a 64-bit hook, got %d-bit", class)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if bytes.Contains(data, []byte("slsteam-moon")) {
		return fmt.Errorf("legacy slsteam-moon hook detected")
	}
	if !bytes.Contains(data, []byte("src/config.cpp")) {
		return fmt.Errorf("official AceSLS hook marker is missing")
	}
	return nil
}

// EnsureOfficialHook always replaces the injected hook with the release's bin/SLSsteam.so.
func EnsureOfficialHook(slsDir string) error {
	source := filepath.Join(slsDir, "bin", "SLSsteam.so")
	if _, err := os.Stat(source); err != nil {
		return fmt.Errorf("official SLSsteam hook is missing from the release: %w", err)
	}

	target := filepath.Join(slsDir, "SLSsteam.so")
	if err := copyFile(source, target, 0755); err != nil {
		return fmt.Errorf("failed to install official SLSsteam hook: %w", err)
	}

	sourceSum, err := fileSHA256(source)
	if err != nil {
		return err
	}
	targetSum, err := fileSHA256(target)
	if err != nil {
		return err
	}
	if sourceSum != targetSum {
		return fmt.Errorf("hook checksum mismatch: source %s, installed %s", sourceSum, targetSum)
	}
	return VerifyAceSLSHook(target)
}
