package steamcmd

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func writeArchive(t *testing.T, entries map[string]string) string {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, content := range entries {
		header := &tar.Header{Name: name, Mode: 0755, Size: int64(len(content))}
		if err := tw.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "steamcmd.tar.gz")
	if err := os.WriteFile(path, buf.Bytes(), 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestExtractTarGz(t *testing.T) {
	archive := writeArchive(t, map[string]string{
		"steamcmd.sh":        "#!/bin/sh\n",
		"linux32/steamcmd":   "binary",
		"linux32/steamerror": "error",
	})
	dest := t.TempDir()
	if err := extractTarGz(archive, dest); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"steamcmd.sh", "linux32/steamcmd"} {
		info, err := os.Stat(filepath.Join(dest, name))
		if err != nil {
			t.Fatalf("missing %s: %v", name, err)
		}
		if info.Mode()&0111 == 0 {
			t.Fatalf("expected executable %s, mode %v", name, info.Mode())
		}
	}
}

func TestExtractTarGzRejectsUnsafePath(t *testing.T) {
	archive := writeArchive(t, map[string]string{"../evil": "no"})
	if err := extractTarGz(archive, t.TempDir()); err == nil {
		t.Fatal("expected unsafe archive path to fail")
	}
}

func TestInstalledUsesXDGDataHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("XDG_DATA_HOME", home)
	if Installed() {
		t.Fatal("expected steamcmd to be absent")
	}
	if err := os.MkdirAll(filepath.Join(InstallDir(), "linux32"), 0755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"steamcmd.sh", "linux32/steamcmd"} {
		if err := os.WriteFile(filepath.Join(InstallDir(), name), []byte("#!/bin/sh\n"), 0755); err != nil {
			t.Fatal(err)
		}
	}
	if !Installed() {
		t.Fatal("expected managed steamcmd to be installed")
	}
	path, err := Path()
	if err != nil || path != BootstrapPath() {
		t.Fatalf("unexpected path %q err=%v", path, err)
	}
}

func TestEnsureInstalledDownloadsArchive(t *testing.T) {
	archive := writeArchive(t, map[string]string{
		"steamcmd.sh":      "#!/bin/sh\n",
		"linux32/steamcmd": "binary",
	})
	data, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(data)
	}))
	defer server.Close()

	t.Setenv("XDG_DATA_HOME", t.TempDir())
	oldURLs := downloadURLs
	downloadURLs = []string{server.URL}
	t.Cleanup(func() { downloadURLs = oldURLs })

	if err := EnsureInstalled(); err != nil {
		t.Fatal(err)
	}
	if !Installed() {
		t.Fatal("expected managed steamcmd to be installed")
	}
}
