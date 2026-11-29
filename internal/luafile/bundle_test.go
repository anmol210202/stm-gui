package luafile

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testLua() string {
	key := strings.Repeat("a", 64)
	return `addappid(620, 1, "` + key + `")
setManifestid(621, "111")
`
}

func TestLoadLuaFileWithMatchingManifest(t *testing.T) {
	dir := t.TempDir()
	luaPath := filepath.Join(dir, "620_12345.lua")
	if err := os.WriteFile(luaPath, []byte(testLua()), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "621_111.manifest"), []byte("manifest-111"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "621_999.manifest"), []byte("other"), 0600); err != nil {
		t.Fatal(err)
	}

	parsed, manifests, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.AppID != 620 || parsed.BuildID != "12345" {
		t.Fatalf("unexpected app/build: %d/%q", parsed.AppID, parsed.BuildID)
	}
	if len(manifests) != 1 || string(manifests[621]) != "manifest-111" {
		t.Fatalf("unexpected manifests: %v", manifests)
	}
}

func TestLoadZipBundle(t *testing.T) {
	buf := new(bytes.Buffer)
	writer := zip.NewWriter(buf)
	for name, content := range map[string]string{
		"620.lua":                 testLua(),
		"config/621_111.manifest": "manifest-111",
		"../evil.lua":             "addappid(999)",
	} {
		entry, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(t.TempDir(), "bundle.zip")
	if err := os.WriteFile(path, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	parsed, manifests, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.AppID != 620 {
		t.Fatalf("unexpected AppID %d", parsed.AppID)
	}
	for _, entry := range parsed.Entries {
		if entry.ID == 999 {
			t.Fatal("path traversal entry was parsed")
		}
	}
	if len(manifests) != 1 || string(manifests[621]) != "manifest-111" {
		t.Fatalf("unexpected manifests: %v", manifests)
	}
}

func TestLoadRejectsUnknownExtension(t *testing.T) {
	path := filepath.Join(t.TempDir(), "manifest.txt")
	if err := os.WriteFile(path, []byte(testLua()), 0600); err != nil {
		t.Fatal(err)
	}
	_, _, err := Load(path)
	if err == nil || !strings.Contains(err.Error(), "expected a .lua or .zip file") {
		t.Fatalf("expected extension error, got %v", err)
	}
}
