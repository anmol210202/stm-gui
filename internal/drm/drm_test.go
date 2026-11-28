package drm

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInspectExecutable(t *testing.T) {
	dir := t.TempDir()
	packed := filepath.Join(dir, "packed.exe")
	writePackedEXE(t, packed, true)

	info, err := inspectExecutable(packed)
	if err != nil {
		t.Fatalf("inspect packed exe: %v", err)
	}
	if !info.Packed {
		t.Fatal("expected packed executable")
	}
	if !strings.Contains(info.Variant, "v3.x") {
		t.Fatalf("unexpected variant: %q", info.Variant)
	}
	if !info.PE64 {
		t.Fatal("expected PE64 executable")
	}

	plain := filepath.Join(dir, "plain.exe")
	if err := os.WriteFile(plain, []byte("not a PE"), 0755); err != nil {
		t.Fatal(err)
	}
	info, err = inspectExecutable(plain)
	if err != nil {
		t.Fatalf("inspect plain exe: %v", err)
	}
	if info.Packed {
		t.Fatal("plain executable should not be marked packed")
	}
}

func TestUnpackAndRestorePath(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "game.exe")
	original := writePackedEXE(t, exe, true)

	cli := filepath.Join(dir, "steamless-cli")
	script := `#!/bin/sh
input=""
for arg in "$@"; do
  case "$arg" in
    --*) ;;
    *) input="$arg" ;;
  esac
done
printf 'unpacked' > "$input.unpacked.exe"
`
	if err := os.WriteFile(cli, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("STEAMLESS_CLI", cli)

	results, err := Unpack(exe)
	if err != nil {
		t.Fatalf("unpack: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("expected 1 unpack result, got %d", len(results))
	}
	got, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "unpacked" {
		t.Fatalf("unexpected unpacked content: %q", got)
	}
	backup, err := os.ReadFile(exe + ".bak")
	if err != nil {
		t.Fatalf("backup missing: %v", err)
	}
	if !bytes.Equal(backup, original) {
		t.Fatal("backup does not match original executable")
	}
	fi, err := os.Stat(exe)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0755 {
		t.Fatalf("expected mode 0755, got %o", fi.Mode().Perm())
	}

	results, err = Restore(exe)
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	if len(results) != 1 || !results[0].Restored {
		t.Fatalf("expected 1 restore result, got %+v", results)
	}
	got, err = os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, original) {
		t.Fatal("restored executable does not match original")
	}
}

func TestResolveGameDirAndCheckApp(t *testing.T) {
	root := t.TempDir()
	steamapps := filepath.Join(root, "steamapps")
	if err := os.MkdirAll(steamapps, 0755); err != nil {
		t.Fatal(err)
	}
	library := "\"libraryfolders\"\n{\n\t\"0\"\n\t{\n\t\t\"path\"\t\t\"" + root + "\"\n\t}\n}\n"
	if err := os.WriteFile(filepath.Join(steamapps, "libraryfolders.vdf"), []byte(library), 0644); err != nil {
		t.Fatal(err)
	}
	manifest := "\"AppState\"\n{\n\t\"appid\"\t\t\"480\"\n\t\"installdir\"\t\t\"game\"\n}\n"
	if err := os.WriteFile(filepath.Join(steamapps, "appmanifest_480.acf"), []byte(manifest), 0644); err != nil {
		t.Fatal(err)
	}
	gameDir := filepath.Join(root, "steamapps", "common", "game")
	if err := os.MkdirAll(gameDir, 0755); err != nil {
		t.Fatal(err)
	}
	writePackedEXE(t, filepath.Join(gameDir, "game.exe"), false)
	t.Setenv("HOME", root)
	t.Setenv("XDG_DATA_HOME", filepath.Join(root, "xdg"))
	t.Setenv("STEAM_DIR", root)

	resolved, err := ResolveGameDir(480)
	if err != nil {
		t.Fatalf("resolve game dir: %v", err)
	}
	if resolved != gameDir {
		t.Fatalf("expected %q, got %q", gameDir, resolved)
	}

	report, err := CheckApp(480)
	if err != nil {
		t.Fatalf("check app: %v", err)
	}
	if report.PackedCount != 1 {
		t.Fatalf("expected 1 packed exe, got %d", report.PackedCount)
	}
}

func writePackedEXE(t *testing.T, path string, pe64 bool) []byte {
	t.Helper()

	bind := append([]byte{0xE8, 0x00, 0x00, 0x00, 0x00, 0x50, 0x53, 0x51, 0x52, 0x56, 0x57, 0x55}, []byte("SteamStub")...)
	if pe64 {
		bind = append([]byte{0xE8, 0x00, 0x00, 0x00, 0x00, 0x50, 0x53, 0x51, 0x52, 0x56, 0x57, 0x55, 0x41, 0x50}, []byte("SteamStub")...)
	}

	data := make([]byte, 0x1000+len(bind))
	copy(data[:2], []byte("MZ"))
	binary.LittleEndian.PutUint32(data[0x3c:0x40], 0x40)
	copy(data[0x40:0x44], []byte("PE\x00\x00"))
	binary.LittleEndian.PutUint16(data[0x46:0x48], 1)
	optionalSize := uint16(0xf0)
	binary.LittleEndian.PutUint16(data[0x54:0x56], optionalSize)
	optionalOffset := 0x40 + 24
	if pe64 {
		binary.LittleEndian.PutUint16(data[optionalOffset:optionalOffset+2], 0x20b)
	} else {
		binary.LittleEndian.PutUint16(data[optionalOffset:optionalOffset+2], 0x10b)
	}
	sectionOffset := optionalOffset + int(optionalSize)
	copy(data[sectionOffset:sectionOffset+5], []byte(".bind"))
	binary.LittleEndian.PutUint32(data[sectionOffset+16:sectionOffset+20], uint32(len(bind)))
	binary.LittleEndian.PutUint32(data[sectionOffset+20:sectionOffset+24], 0x1000)
	copy(data[0x1000:], bind)

	if err := os.WriteFile(path, data, 0755); err != nil {
		t.Fatal(err)
	}
	return data
}
