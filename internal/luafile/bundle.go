package luafile

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	pathpkg "path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

const maxManifestFileSize = 16 << 20

var manifestFileRe = regexp.MustCompile(`^(\d+)_(\d+)\.manifest$`)

// Load reads a .lua file, a directory containing one, or a zip bundle. It also
// loads manifest files that match active pins in the same source.
func Load(source string) (*File, map[int][]byte, error) {
	info, err := os.Stat(source)
	if err != nil {
		return nil, nil, fmt.Errorf("opening lua import: %w", err)
	}
	if info.IsDir() {
		return loadDir(source)
	}
	switch strings.ToLower(filepath.Ext(source)) {
	case ".zip":
		return loadZip(source)
	case ".lua":
		return loadLuaFile(source)
	default:
		return nil, nil, fmt.Errorf("expected a .lua or .zip file, got %q", filepath.Ext(source))
	}
}

func loadDir(dir string) (*File, map[int][]byte, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, fmt.Errorf("reading lua import directory: %w", err)
	}
	var selected string
	for _, entry := range entries {
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), ".lua") {
			continue
		}
		if selected == "" || preferLuaFile(selected, entry.Name()) {
			selected = entry.Name()
		}
	}
	if selected == "" {
		return nil, nil, fmt.Errorf("no .lua file found in %s", dir)
	}
	return loadLuaFile(filepath.Join(dir, selected))
}

func preferLuaFile(current, candidate string) bool {
	currentID, _ := parseFileName(current)
	candidateID, _ := parseFileName(candidate)
	if currentID <= 0 && candidateID > 0 {
		return true
	}
	if currentID > 0 && candidateID <= 0 {
		return false
	}
	return candidate < current
}

func loadLuaFile(path string) (*File, map[int][]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, fmt.Errorf("reading lua file: %w", err)
	}
	parsed, err := ParseBytes(path, data)
	if err != nil {
		return nil, nil, err
	}
	return parsed, loadManifestFiles(filepath.Dir(path), parsed.ActivePins()), nil
}

func loadManifestFiles(dir string, pins map[int]string) map[int][]byte {
	manifests := make(map[int][]byte)
	for depotID, manifestID := range pins {
		name := fmt.Sprintf("%d_%s.manifest", depotID, manifestID)
		path := filepath.Join(dir, name)
		info, err := os.Stat(path)
		if err != nil || info.Size() == 0 || info.Size() > maxManifestFileSize {
			continue
		}
		data, err := os.ReadFile(path)
		if err == nil && len(data) > 0 {
			manifests[depotID] = data
		}
	}
	return manifests
}

func loadZip(source string) (*File, map[int][]byte, error) {
	reader, err := zip.OpenReader(source)
	if err != nil {
		return nil, nil, fmt.Errorf("opening lua bundle: %w", err)
	}
	defer reader.Close()

	var luaEntry *zip.File
	for _, entry := range reader.File {
		name := pathpkg.Clean(pathpkg.Base(entry.Name))
		if entry.FileInfo().IsDir() || !validEntryName(entry.Name) {
			continue
		}
		if !strings.EqualFold(filepath.Ext(name), ".lua") {
			continue
		}
		if luaEntry == nil || preferLuaFile(luaEntry.Name, entry.Name) {
			luaEntry = entry
		}
	}
	if luaEntry == nil {
		return nil, nil, fmt.Errorf("lua bundle contains no .lua file")
	}

	data, err := readZipEntry(luaEntry, maxLuaFileSize)
	if err != nil {
		return nil, nil, err
	}
	parsed, err := ParseBytes(filepath.Join(source, luaEntry.Name), data)
	if err != nil {
		return nil, nil, err
	}

	pins := parsed.ActivePins()
	manifests := make(map[int][]byte)
	for _, entry := range reader.File {
		if entry.FileInfo().IsDir() || !validEntryName(entry.Name) {
			continue
		}
		match := manifestFileRe.FindStringSubmatch(pathpkg.Base(entry.Name))
		if match == nil {
			continue
		}
		depotID, err := strconv.Atoi(match[1])
		if err != nil || pins[depotID] != match[2] {
			continue
		}
		manifestData, err := readZipEntry(entry, maxManifestFileSize)
		if err != nil {
			return nil, nil, err
		}
		if len(manifestData) > 0 {
			manifests[depotID] = manifestData
		}
	}
	return parsed, manifests, nil
}

func validEntryName(name string) bool {
	if strings.HasPrefix(name, "/") || strings.HasPrefix(name, `\`) {
		return false
	}
	for _, part := range strings.Split(strings.ReplaceAll(name, `\`, "/"), "/") {
		if part == ".." {
			return false
		}
	}
	return true
}

func readZipEntry(entry *zip.File, limit int64) ([]byte, error) {
	reader, err := entry.Open()
	if err != nil {
		return nil, fmt.Errorf("opening bundle entry %s: %w", entry.Name, err)
	}
	defer reader.Close()
	data, err := io.ReadAll(io.LimitReader(reader, limit))
	if err != nil {
		return nil, fmt.Errorf("reading bundle entry %s: %w", entry.Name, err)
	}
	return data, nil
}
