package assets

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

//go:embed cloud_redirect_64.so.gz
var CloudRedirect64SoGz []byte

//go:embed cloud_redirect_cli_64.gz
var CloudRedirect64CliGz []byte

func decompress(gzData []byte) ([]byte, error) {
	if len(gzData) == 0 {
		return nil, fmt.Errorf("empty compressed asset")
	}
	r, err := gzip.NewReader(bytes.NewReader(gzData))
	if err != nil {
		return nil, err
	}
	defer r.Close()

	return io.ReadAll(r)
}

// GetEmbeddedCloudRedirect returns the raw 64-bit ELF bytes for cloud_redirect.so.
func GetEmbeddedCloudRedirect(arch string) ([]byte, error) {
	return decompress(CloudRedirect64SoGz)
}

// GetEmbeddedCloudRedirectCLI returns the raw 64-bit ELF bytes for cloud_redirect_cli.
func GetEmbeddedCloudRedirectCLI(arch string) ([]byte, error) {
	return decompress(CloudRedirect64CliGz)
}

// ExtractCloudRedirect writes out the 64-bit cloud_redirect.so and cloud_redirect_cli
// into destDir, with 0755 permissions. It also mirrors them into x86_64.
func ExtractCloudRedirect(arch string, destDir string) error {
	if err := os.MkdirAll(destDir, 0755); err != nil {
		return fmt.Errorf("failed to create destination dir: %w", err)
	}

	soBytes, err := GetEmbeddedCloudRedirect(arch)
	if err != nil {
		return fmt.Errorf("failed to decompress cloud_redirect.so: %w", err)
	}

	cliBytes, err := GetEmbeddedCloudRedirectCLI(arch)
	if err != nil {
		return fmt.Errorf("failed to decompress cloud_redirect_cli: %w", err)
	}

	soPath := filepath.Join(destDir, "cloud_redirect.so")
	if err := os.WriteFile(soPath, soBytes, 0755); err != nil {
		return fmt.Errorf("failed to write cloud_redirect.so: %w", err)
	}

	cliPath := filepath.Join(destDir, "cloud_redirect_cli")
	if err := os.WriteFile(cliPath, cliBytes, 0755); err != nil {
		return fmt.Errorf("failed to write cloud_redirect_cli: %w", err)
	}

	subDir := filepath.Join(destDir, "x86_64")
	_ = os.MkdirAll(subDir, 0755)
	_ = os.WriteFile(filepath.Join(subDir, "cloud_redirect.so"), soBytes, 0755)
	_ = os.WriteFile(filepath.Join(subDir, "cloud_redirect_cli"), cliBytes, 0755)

	return nil
}
