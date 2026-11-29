package assets

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"stm/internal/config"
)

func TestExtractCloudRedirect64(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "cr_test_64_*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tmpDir)

	if err := ExtractCloudRedirect("x86_64", tmpDir); err != nil {
		t.Fatalf("ExtractCloudRedirect failed: %v", err)
	}

	soPath := filepath.Join(tmpDir, "cloud_redirect.so")
	cliPath := filepath.Join(tmpDir, "cloud_redirect_cli")

	for _, p := range []string{soPath, cliPath} {
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatalf("file not found: %s", p)
		}
		if fi.Size() == 0 {
			t.Fatalf("file is empty: %s", p)
		}
		if fi.Mode()&0111 == 0 {
			t.Fatalf("file is not executable: %s", p)
		}
	}

	// Verify ELF class 64-bit (EI_CLASS byte at index 4 == 2)
	header := make([]byte, 5)
	f, err := os.Open(soPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.Read(header); err != nil {
		t.Fatal(err)
	}
	if string(header[:4]) != "\x7fELF" {
		t.Fatalf("invalid ELF magic: %v", header[:4])
	}
	if header[4] != 2 {
		t.Fatalf("expected ELF64 (EI_CLASS=2), got %d", header[4])
	}
}

func TestExtractCloudRedirectAlwaysUses64Bit(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "cr_test_64_*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tmpDir)

	if err := ExtractCloudRedirect("i686", tmpDir); err != nil {
		t.Fatalf("ExtractCloudRedirect failed: %v", err)
	}

	soPath := filepath.Join(tmpDir, "cloud_redirect.so")
	header := make([]byte, 5)
	f, err := os.Open(soPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.Read(header); err != nil {
		t.Fatal(err)
	}
	if string(header[:4]) != "\x7fELF" {
		t.Fatalf("invalid ELF magic: %v", header[:4])
	}
	if header[4] != 2 {
		t.Fatalf("expected ELF64 (EI_CLASS=2), got %d", header[4])
	}
}

func TestEmbeddedCloudRedirectMatchesManifest(t *testing.T) {
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	component := manifest.Components["cloudredirect_64"]

	cases := []struct {
		name     string
		data     func() ([]byte, error)
		expected string
	}{
		{"so", func() ([]byte, error) { return GetEmbeddedCloudRedirect("x86_64") }, component.SoSHA256},
		{"cli", func() ([]byte, error) { return GetEmbeddedCloudRedirectCLI("x86_64") }, component.CliSHA256},
	}
	for _, tc := range cases {
		data, err := tc.data()
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		sum := sha256.Sum256(data)
		if got := hex.EncodeToString(sum[:]); got != tc.expected {
			t.Errorf("%s sha256 = %s, want %s", tc.name, got, tc.expected)
		}
	}
}
