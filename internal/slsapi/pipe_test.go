package slsapi

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func newTestFIFO(t *testing.T) (string, *os.File) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "SLSsteam.API")
	if err := syscall.Mkfifo(path, 0600); err != nil {
		t.Fatal(err)
	}
	reader, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reader.Close() })
	return path, reader
}

func readPipe(t *testing.T, reader *os.File) string {
	t.Helper()
	var out strings.Builder
	buf := make([]byte, 4096)
	for i := 0; i < 20; i++ {
		n, err := reader.Read(buf)
		if n > 0 {
			out.Write(buf[:n])
		}
		if out.Len() > 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
		_ = err
	}
	return out.String()
}

func TestGetPipePath(t *testing.T) {
	ResetPipePath()
	t.Cleanup(ResetPipePath)
	if got := GetPipePath(); got != DefaultPipePath {
		t.Fatalf("expected %q, got %q", DefaultPipePath, got)
	}
	SetCustomPipePath("/tmp/custom.api")
	if got := GetPipePath(); got != "/tmp/custom.api" {
		t.Fatalf("custom pipe path ignored: %q", got)
	}
}

func TestPipeValidation(t *testing.T) {
	path, _ := newTestFIFO(t)
	if !IsPipeAvailable(path) {
		t.Fatal("expected FIFO to be available")
	}

	regular := filepath.Join(t.TempDir(), "regular.api")
	if err := os.WriteFile(regular, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if !IsPipeAvailable(regular) {
		t.Fatal("regular API file must be treated as available")
	}
	if err := SendCommand("install|620|0", regular); err != nil {
		t.Fatalf("SendCommand to regular API file failed: %v", err)
	}
	data, err := os.ReadFile(regular)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "install|620|0\n" {
		t.Fatalf("unexpected regular API file content: %q", data)
	}

	link := filepath.Join(t.TempDir(), "link.api")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if IsPipeAvailable(link) {
		t.Fatal("symlink must not be treated as a pipe")
	}
}

func TestSendCommand(t *testing.T) {
	path, reader := newTestFIFO(t)
	if err := InstallApp(620, 0, path); err != nil {
		t.Fatalf("InstallApp failed: %v", err)
	}
	if got := readPipe(t, reader); got != "install|620|0\n" {
		t.Fatalf("unexpected install command: %q", got)
	}
	if err := UninstallApp(620, path); err != nil {
		t.Fatalf("UninstallApp failed: %v", err)
	}
	if got := readPipe(t, reader); got != "uninstall|620\n" {
		t.Fatalf("unexpected uninstall command: %q", got)
	}
	if err := DumpLibraries(path); err != nil {
		t.Fatalf("DumpLibraries failed: %v", err)
	}
	if got := readPipe(t, reader); got != "dumplibraries\n" {
		t.Fatalf("unexpected dumplibraries command: %q", got)
	}
	if err := SetCompat(620, "proton|experimental", path); err == nil {
		t.Fatal("SetCompat must reject pipe delimiters")
	}
}

func TestSendCommandRejectsInjection(t *testing.T) {
	path, _ := newTestFIFO(t)
	for _, cmd := range []string{"", "  ", "install|620|0\nuninstall|620", "install|620|0\r\nuninstall|620"} {
		if err := SendCommand(cmd, path); err == nil {
			t.Fatalf("SendCommand accepted invalid command %q", cmd)
		}
	}
}

func TestRetrySendCommandAsync(t *testing.T) {
	path, reader := newTestFIFO(t)
	RetrySendCommandAsync("install|440|0", 5, 10*time.Millisecond, path)
	if got := readPipe(t, reader); got != "install|440|0\n" {
		t.Fatalf("expected retry to write exactly one command, got %q", got)
	}
}
