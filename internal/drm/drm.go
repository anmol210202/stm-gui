package drm

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"stm/internal/steam"
)

type Executable struct {
	Path    string
	Packed  bool
	Variant string
	PE64    bool
}

type Report struct {
	Target      string
	AppID       int
	GameDir     string
	Executables []Executable
	PackedCount int
}

type Result struct {
	Path     string
	Backup   string
	Unpacked string
	Restored bool
}

func Check(target string) (*Report, error) {
	appID, err := strconv.Atoi(strings.TrimSpace(target))
	if err == nil && appID > 0 {
		return CheckApp(appID)
	}
	return CheckPath(target)
}

func CheckApp(appID int) (*Report, error) {
	gameDir, err := ResolveGameDir(appID)
	if err != nil {
		return nil, err
	}
	return buildReport(strconv.Itoa(appID), appID, gameDir)
}

func CheckPath(path string) (*Report, error) {
	abs, err := filepath.Abs(strings.TrimSpace(path))
	if err != nil {
		return nil, err
	}
	fi, err := os.Stat(abs)
	if err != nil {
		return nil, fmt.Errorf("path not found: %s", abs)
	}
	if fi.IsDir() {
		return buildReport(abs, 0, abs)
	}

	entries := make([]Executable, 0, 1)
	info, err := inspectExecutable(abs)
	if err != nil {
		return nil, err
	}
	entries = append(entries, info)
	count := 0
	if info.Packed {
		count++
	}
	return &Report{Target: abs, Executables: entries, PackedCount: count}, nil
}

func buildReport(target string, appID int, root string) (*Report, error) {
	paths, err := scanExecutables(root)
	if err != nil {
		return nil, err
	}
	entries := make([]Executable, 0, len(paths))
	packed := 0
	for _, p := range paths {
		info, err := inspectExecutable(p)
		if err != nil {
			continue
		}
		entries = append(entries, info)
		if info.Packed {
			packed++
		}
	}
	return &Report{Target: target, AppID: appID, GameDir: root, Executables: entries, PackedCount: packed}, nil
}

func ResolveGameDir(appID int) (string, error) {
	steamDir, err := steam.FindSteamDir()
	if err != nil || steamDir == "" {
		return "", fmt.Errorf("could not locate Steam installation directory")
	}

	steamappsDirs := []string{filepath.Join(steamDir, "steamapps")}
	for _, vdfPath := range []string{
		filepath.Join(steamDir, "steamapps", "libraryfolders.vdf"),
		filepath.Join(steamDir, "config", "libraryfolders.vdf"),
	} {
		data, err := os.ReadFile(vdfPath)
		if err != nil {
			continue
		}
		doc, err := steam.ParseVDF(string(data))
		if err != nil || doc == nil {
			continue
		}
		for _, root := range doc.Roots {
			for _, child := range root.Children {
				path := strings.TrimSpace(child.Get("path"))
				if path == "" {
					continue
				}
				steamappsDirs = append(steamappsDirs, filepath.Join(path, "steamapps"))
			}
		}
	}

	for _, steamappsDir := range steamappsDirs {
		manifest := filepath.Join(steamappsDir, fmt.Sprintf("appmanifest_%d.acf", appID))
		data, err := os.ReadFile(manifest)
		if err != nil {
			continue
		}
		doc, err := steam.ParseVDF(string(data))
		if err != nil || doc == nil {
			continue
		}
		for _, root := range doc.Roots {
			installDir := strings.TrimSpace(root.Get("installdir"))
			if installDir == "" {
				continue
			}
			gameDir := filepath.Join(steamappsDir, "common", installDir)
			if fi, err := os.Stat(gameDir); err == nil && fi.IsDir() {
				return gameDir, nil
			}
		}
	}

	return "", fmt.Errorf("install directory for AppID %d was not found", appID)
}

func Unpack(target string) ([]Result, error) {
	appID, err := strconv.Atoi(strings.TrimSpace(target))
	var paths []string
	if err == nil && appID > 0 {
		gameDir, err := ResolveGameDir(appID)
		if err != nil {
			return nil, err
		}
		paths, err = scanExecutables(gameDir)
		if err != nil {
			return nil, err
		}
	} else {
		paths, err = scanExecutables(strings.TrimSpace(target))
		if err != nil {
			return nil, err
		}
	}

	results := make([]Result, 0, len(paths))
	for _, path := range paths {
		info, err := inspectExecutable(path)
		if err != nil || !info.Packed {
			continue
		}

		backup := path + ".bak"
		if _, err := os.Stat(backup); os.IsNotExist(err) {
			if err := copyFile(path, backup); err != nil {
				return results, fmt.Errorf("backup failed for %s: %w", path, err)
			}
		}

		command, args, err := steamlessCommand(path)
		if err != nil {
			return results, err
		}
		output, err := exec.Command(command, args...).CombinedOutput()
		if err != nil {
			return results, fmt.Errorf("Steamless failed for %s: %w: %s", path, err, strings.TrimSpace(string(output)))
		}

		unpacked := path + ".unpacked.exe"
		if _, err := os.Stat(unpacked); err != nil {
			return results, fmt.Errorf("Steamless did not produce %s", unpacked)
		}
		mode := os.FileMode(0755)
		if fi, err := os.Stat(backup); err == nil {
			mode = fi.Mode().Perm()
		}
		if err := os.Rename(unpacked, path); err != nil {
			return results, fmt.Errorf("replace failed for %s: %w", path, err)
		}
		_ = os.Chmod(path, mode)
		results = append(results, Result{Path: path, Backup: backup, Unpacked: path})
	}

	return results, nil
}

func Restore(target string) ([]Result, error) {
	appID, err := strconv.Atoi(strings.TrimSpace(target))
	var paths []string
	if err == nil && appID > 0 {
		gameDir, err := ResolveGameDir(appID)
		if err != nil {
			return nil, err
		}
		paths, err = scanExecutables(gameDir)
		if err != nil {
			return nil, err
		}
	} else {
		paths, err = scanExecutables(strings.TrimSpace(target))
		if err != nil {
			return nil, err
		}
	}

	results := make([]Result, 0, len(paths))
	for _, path := range paths {
		backup := path + ".bak"
		if _, err := os.Stat(backup); err != nil {
			continue
		}
		mode := os.FileMode(0755)
		if fi, err := os.Stat(backup); err == nil {
			mode = fi.Mode().Perm()
		}
		if err := copyFile(backup, path); err != nil {
			return results, fmt.Errorf("restore failed for %s: %w", path, err)
		}
		_ = os.Chmod(path, mode)
		results = append(results, Result{Path: path, Backup: backup, Restored: true})
	}

	return results, nil
}

func scanExecutables(root string) ([]string, error) {
	abs, err := filepath.Abs(strings.TrimSpace(root))
	if err != nil {
		return nil, err
	}
	fi, err := os.Stat(abs)
	if err != nil {
		return nil, fmt.Errorf("path not found: %s", abs)
	}
	if !fi.IsDir() {
		return []string{abs}, nil
	}

	var paths []string
	err = filepath.WalkDir(abs, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if entry.IsDir() {
			name := strings.ToLower(entry.Name())
			if path != abs && (name == "_commonredist" || name == "redist" || name == "steamworks") {
				return filepath.SkipDir
			}
			return nil
		}
		lower := strings.ToLower(path)
		if !strings.HasSuffix(lower, ".exe") || strings.HasSuffix(lower, ".unpacked.exe") || strings.HasSuffix(lower, ".bak") {
			return nil
		}
		paths = append(paths, path)
		return nil
	})
	return paths, err
}

func inspectExecutable(path string) (Executable, error) {
	info := Executable{Path: path}
	data, err := os.ReadFile(path)
	if err != nil {
		return info, err
	}
	if len(data) < 0x40 || !bytes.Equal(data[:2], []byte("MZ")) {
		return info, nil
	}
	peOffset := int(binary.LittleEndian.Uint32(data[0x3c:0x40]))
	if peOffset < 0 || peOffset+24 > len(data) || !bytes.Equal(data[peOffset:peOffset+4], []byte("PE\x00\x00")) {
		return info, nil
	}

	sectionCount := int(binary.LittleEndian.Uint16(data[peOffset+6 : peOffset+8]))
	optionalSize := int(binary.LittleEndian.Uint16(data[peOffset+20 : peOffset+22]))
	optionalOffset := peOffset + 24
	if optionalOffset+optionalSize > len(data) || optionalSize < 2 {
		return info, nil
	}
	info.PE64 = binary.LittleEndian.Uint16(data[optionalOffset:optionalOffset+2]) == 0x20b

	sectionOffset := optionalOffset + optionalSize
	for i := 0; i < sectionCount; i++ {
		header := sectionOffset + i*40
		if header+40 > len(data) {
			break
		}
		name := strings.TrimRight(string(data[header:header+8]), "\x00")
		if !strings.EqualFold(name, ".bind") {
			continue
		}
		info.Packed = true
		rawSize := int(binary.LittleEndian.Uint32(data[header+16 : header+20]))
		rawOffset := int(binary.LittleEndian.Uint32(data[header+20 : header+24]))
		if rawOffset >= 0 && rawOffset+rawSize <= len(data) {
			info.Variant = detectVariant(data[rawOffset:rawOffset+rawSize], info.PE64)
		} else {
			info.Variant = "SteamStub (.bind section)"
		}
		break
	}

	return info, nil
}

func detectVariant(bind []byte, pe64 bool) string {
	v3x64 := []byte{0xE8, 0x00, 0x00, 0x00, 0x00, 0x50, 0x53, 0x51, 0x52, 0x56, 0x57, 0x55, 0x41, 0x50}
	v3x86 := []byte{0xE8, 0x00, 0x00, 0x00, 0x00, 0x50, 0x53, 0x51, 0x52, 0x56, 0x57, 0x55}
	if bytes.Contains(bind, v3x64) {
		return "SteamStub v3.x (64-bit)"
	}
	if bytes.Contains(bind, v3x86) {
		return "SteamStub v3.x (32-bit)"
	}
	if bytes.Contains(bind, []byte("SteamStub")) {
		if pe64 {
			return "SteamStub v1/2.x (64-bit)"
		}
		return "SteamStub v1/2.x (32-bit)"
	}
	return "SteamStub (.bind section)"
}

func steamlessCommand(input string) (string, []string, error) {
	var candidates []string
	if configured := strings.TrimSpace(os.Getenv("STEAMLESS_CLI")); configured != "" {
		candidates = append(candidates, configured)
	}
	if home, err := os.UserHomeDir(); err == nil {
		candidates = append(candidates,
			filepath.Join(home, ".local/share/SLSsteam/steamless-bin/Steamless.CLI.exe"),
			filepath.Join(home, ".local/share/SLSsteam/tools/steamless-bin/Steamless.CLI.exe"),
			filepath.Join(home, ".local/share/SLSsteam/steamstub-bypass/Steamless.CLI.exe"),
		)
	}
	for _, name := range []string{"Steamless.CLI.exe", "Steamless.CLI", "steamless"} {
		if found, err := exec.LookPath(name); err == nil {
			candidates = append(candidates, found)
		}
	}

	for _, candidate := range candidates {
		fi, err := os.Stat(candidate)
		if err != nil || fi.IsDir() {
			continue
		}
		args := []string{"--quiet", "--realign", "--recalcchecksum", input}
		ext := strings.ToLower(filepath.Ext(candidate))
		if ext == ".exe" {
			wine := strings.TrimSpace(os.Getenv("WINE"))
			if wine == "" {
				wine, err = exec.LookPath("wine")
				if err != nil {
					return "", nil, fmt.Errorf("wine is required to run %s; set WINE to its path", candidate)
				}
			}
			return wine, append([]string{candidate}, args...), nil
		}
		if ext == ".dll" {
			return "dotnet", append([]string{candidate}, args...), nil
		}
		return candidate, args, nil
	}

	return "", nil, fmt.Errorf("Steamless CLI not found; set STEAMLESS_CLI or install Steamless under ~/.local/share/SLSsteam/steamless-bin")
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	fi, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, fi.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Chmod(dst, fi.Mode().Perm())
}
