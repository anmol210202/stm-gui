package luafile

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const maxLuaFileSize = 8 << 20

var (
	addAppRe          = regexp.MustCompile(`addappid\s*\(\s*(\d+)(?:\s*,\s*(\d+))?(?:\s*,\s*["']([^"']*)["'])?\s*\)`)
	pinRe             = regexp.MustCompile(`setManifestid\s*\(\s*(\d+)\s*,\s*["'](\d+)["'](?:\s*,\s*["']?(\d+)["']?)?\s*\)`)
	legacyRe          = regexp.MustCompile(`setManifestid\s*\(\s*["'](\d+)["'](?:\s*,\s*["']?(\d+)["']?)?\s*\)`)
	tokenRe           = regexp.MustCompile(`addtoken\s*\(\s*(\d+)\s*,\s*["']?([^"'\s,\)]+)["']?\s*\)`)
	keyRe             = regexp.MustCompile(`(?i)^[a-f0-9]{64}$`)
	fileRe            = regexp.MustCompile(`^(\d+)(?:_(\d+))?$`)
	luaCommentRe      = regexp.MustCompile(`--\s*(.*)$`)
	luaAppIDCommentRe = regexp.MustCompile(`(?i)\(?\bapp\s*id\s*[:=]\s*(\d+)\)?`)
	luaSectionMainRe  = regexp.MustCompile(`(?i)\b(main\s+(?:app\s+)?depots?|base\s+content)\b`)
	luaSectionDLCRe   = regexp.MustCompile(`(?i)\b(dlc'?s?|downloadable\s+content)\b`)
	luaSectionShareRe = regexp.MustCompile(`(?i)\b(shared\s+depots?|runtimes?|redistributables?)\b`)
	luaOSTagRe        = regexp.MustCompile(`(?i)\b(windows|linux|macosx?|android)\b`)
	luaBuildCommentRe = regexp.MustCompile(`(?i)^--\s*build\s*:\s*(\d+)`)
	luaBlacklistRe    = regexp.MustCompile(`(?i)\bdepots?\s+([0-9][0-9,\s]*):\s*blacklisted`)
)

// CommentAppNames extracts human-readable names for bare addappid entries from
// trailing comments or preceding "AppID: N" comments.
func CommentAppNames(content string) map[int]string {
	names := make(map[int]string)
	pending := make(map[int]string)

	for _, raw := range strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "--") {
			for _, id := range commentAppIDs(trimmed) {
				if name := cleanCommentName(trimmed, id); name != "" {
					pending[id] = name
				}
			}
			continue
		}

		found := false
		for _, match := range addAppRe.FindAllStringSubmatch(trimmed, -1) {
			if match[2] != "" || match[3] != "" {
				continue
			}
			id, err := strconv.Atoi(match[1])
			if err != nil || id <= 0 {
				continue
			}
			found = true
			name := trailingCommentName(trimmed, id)
			if name == "" {
				name = pending[id]
			}
			if name != "" {
				names[id] = name
			}
			delete(pending, id)
		}
		if !found {
			pending = make(map[int]string)
		}
	}

	return names
}

func commentAppIDs(comment string) []int {
	ids := []int{}
	for _, match := range luaAppIDCommentRe.FindAllStringSubmatch(comment, -1) {
		id, err := strconv.Atoi(match[1])
		if err == nil && id > 0 {
			ids = append(ids, id)
		}
	}
	return ids
}

func luaOSList(line string) []string {
	matches := luaOSTagRe.FindAllStringSubmatch(line, -1)
	if len(matches) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(matches))
	result := make([]string, 0, len(matches))
	for _, match := range matches {
		value := strings.ToLower(match[1])
		if value == "macosx" {
			value = "macos"
		}
		if !seen[value] {
			seen[value] = true
			result = append(result, value)
		}
	}
	return result
}

func trailingCommentName(line string, appID int) string {
	match := luaCommentRe.FindStringSubmatch(line)
	if match == nil {
		return ""
	}
	return cleanCommentName(match[1], appID)
}

func cleanCommentName(comment string, appID int) string {
	name := luaAppIDCommentRe.ReplaceAllString(comment, "")
	name = strings.TrimSpace(strings.Trim(name, "()[]{} ,;:-"))
	if isPlaceholderComment(name, appID) {
		return ""
	}
	return name
}

func isPlaceholderComment(name string, appID int) bool {
	if name == "" || strings.HasPrefix(name, "(") || strings.HasPrefix(name, "[") {
		return true
	}
	return strings.EqualFold(name, fmt.Sprintf("App %d", appID))
}

// Entry is an addappid declaration. Disabled entries are preserved from
// commented lines but are not applied.
type Entry struct {
	ID      int
	Key     string
	Name    string
	Enabled bool
	Line    int
}

// Pin is a setManifestid declaration. Locked pins come from active lines.
type Pin struct {
	DepotID    int
	ManifestID string
	Size       int64
	Locked     bool
	Line       int
}

// Depot is a depot declaration discovered in a Lua script.
type Depot struct {
	ID       int
	Role     string
	Size     int64
	OSList   []string
	DLCAppID int
}

// File is a statically parsed SteamTools/LuaTools/Lumen Lua script.
type File struct {
	SourcePath        string
	SHA256            string
	AppID             int
	BuildID           string
	Entries           []Entry
	Pins              []Pin
	Depots            []Depot
	BlacklistedDepots []int
	Tokens            map[int]string
}

// ParseBytes parses a Lua file without executing it.
func ParseBytes(sourcePath string, data []byte) (*File, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("lua file is empty: %s", sourcePath)
	}
	if len(data) > maxLuaFileSize {
		return nil, fmt.Errorf("lua file exceeds %d bytes", maxLuaFileSize)
	}
	if bytes.IndexByte(data, 0) >= 0 {
		return nil, fmt.Errorf("lua file contains binary data")
	}

	sum := sha256.Sum256(data)
	f := &File{
		SourcePath: sourcePath,
		SHA256:     hex.EncodeToString(sum[:]),
		Tokens:     make(map[int]string),
	}
	f.AppID, f.BuildID = parseFileName(sourcePath)
	if f.BuildID == "" {
		f.BuildID = headerBuildID(string(data))
	}
	commentNames := CommentAppNames(string(data))

	var legacy []Pin
	depots := make(map[int]*Depot)
	blacklisted := make(map[int]bool)
	sectionRole := "base"
	sectionDLCID := 0
	sawSection := false
	ensureDepot := func(id int) *Depot {
		depot := depots[id]
		if depot == nil {
			depot = &Depot{ID: id, Role: sectionRole}
			if sectionRole == "dlc" {
				depot.DLCAppID = sectionDLCID
			}
			depots[id] = depot
		}
		if sectionRole == "dlc" && depot.DLCAppID <= 0 {
			depot.DLCAppID = sectionDLCID
		}
		return depot
	}
	mergeOS := func(depot *Depot, values []string) {
		seen := make(map[string]bool, len(depot.OSList))
		for _, value := range depot.OSList {
			seen[value] = true
		}
		for _, value := range values {
			if !seen[value] {
				seen[value] = true
				depot.OSList = append(depot.OSList, value)
			}
		}
	}

	for lineNo, raw := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		commented := strings.HasPrefix(line, "--")
		if commented {
			comment := strings.TrimSpace(strings.TrimPrefix(line, "--"))
			switch {
			case luaSectionShareRe.MatchString(comment):
				sectionRole = "shared"
				sectionDLCID = 0
				sawSection = true
			case luaSectionDLCRe.MatchString(comment):
				sectionRole = "dlc"
				sectionDLCID = 0
				sawSection = true
			case luaSectionMainRe.MatchString(comment):
				sectionRole = "base"
				sectionDLCID = 0
				sawSection = true
			}
			if ids := commentAppIDs(comment); len(ids) > 0 {
				sectionDLCID = ids[0]
				if f.AppID > 0 && ids[0] != f.AppID {
					sectionRole = "dlc"
					sawSection = true
				}
			}
			if match := luaBlacklistRe.FindStringSubmatch(comment); match != nil {
				for _, part := range strings.Split(match[1], ",") {
					id, err := strconv.Atoi(strings.TrimSpace(part))
					if err == nil && id > 0 {
						blacklisted[id] = true
					}
				}
			}
		}

		for _, match := range addAppRe.FindAllStringSubmatch(line, -1) {
			id, err := strconv.Atoi(match[1])
			if err != nil || id <= 0 {
				continue
			}
			key := strings.ToLower(strings.TrimSpace(match[3]))
			if key != "" && !keyRe.MatchString(key) {
				if !commented {
					return nil, fmt.Errorf("line %d: invalid depot key for %d", lineNo+1, id)
				}
				key = ""
			}
			name := ""
			if !commented && key == "" {
				name = commentNames[id]
			}
			f.Entries = append(f.Entries, Entry{
				ID:      id,
				Key:     key,
				Name:    name,
				Enabled: !commented,
				Line:    lineNo + 1,
			})
			if commented {
				continue
			}
			if key != "" {
				if id != f.AppID {
					mergeOS(ensureDepot(id), luaOSList(line))
				}
			} else if sectionRole == "dlc" {
				sectionDLCID = id
			}
		}

		for _, match := range pinRe.FindAllStringSubmatch(line, -1) {
			pin, err := newPin(match[1], match[2], match[3], !commented, lineNo+1)
			if err != nil {
				return nil, err
			}
			f.Pins = append(f.Pins, pin)
			if !commented && pin.Locked && pin.DepotID > 0 && pin.DepotID != f.AppID {
				depot := ensureDepot(pin.DepotID)
				if pin.Size > 0 {
					depot.Size = pin.Size
				}
				mergeOS(depot, luaOSList(line))
			}
		}

		for _, match := range legacyRe.FindAllStringSubmatch(line, -1) {
			pin, err := newPin("", match[1], match[2], !commented, lineNo+1)
			if err != nil {
				return nil, err
			}
			legacy = append(legacy, pin)
		}

		if !commented {
			for _, match := range tokenRe.FindAllStringSubmatch(line, -1) {
				id, err := strconv.Atoi(match[1])
				if err != nil || id <= 0 || strings.TrimSpace(match[2]) == "" {
					continue
				}
				f.Tokens[id] = match[2]
			}
		}
	}

	if f.AppID <= 0 {
		f.AppID = f.firstKeyedID()
	}
	delete(depots, f.AppID)
	depotIDs := make([]int, 0, len(depots))
	for id := range depots {
		depotIDs = append(depotIDs, id)
	}
	sort.Ints(depotIDs)
	f.Depots = make([]Depot, 0, len(depotIDs))
	for _, id := range depotIDs {
		depot := depots[id]
		if depot.Role == "" {
			depot.Role = "base"
		}
		if !sawSection && depot.Role == "base" {
			depot.Role = "unknown"
		}
		f.Depots = append(f.Depots, *depot)
	}
	for id := range blacklisted {
		f.BlacklistedDepots = append(f.BlacklistedDepots, id)
	}
	sort.Ints(f.BlacklistedDepots)
	if err := f.resolveLegacyPins(legacy); err != nil {
		return nil, err
	}
	return f, nil
}

func newPin(depotRaw, manifestRaw, sizeRaw string, locked bool, line int) (Pin, error) {
	if _, err := strconv.ParseUint(manifestRaw, 10, 64); err != nil {
		return Pin{}, fmt.Errorf("line %d: invalid manifest ID %q", line, manifestRaw)
	}
	pin := Pin{
		ManifestID: manifestRaw,
		Locked:     locked,
		Line:       line,
	}
	if depotRaw != "" {
		id, err := strconv.Atoi(depotRaw)
		if err != nil || id <= 0 {
			return Pin{}, fmt.Errorf("line %d: invalid depot ID %q", line, depotRaw)
		}
		pin.DepotID = id
	}
	if sizeRaw != "" {
		size, err := strconv.ParseInt(sizeRaw, 10, 64)
		if err != nil {
			return Pin{}, fmt.Errorf("line %d: invalid manifest size %q", line, sizeRaw)
		}
		pin.Size = size
	}
	return pin, nil
}

func (f *File) resolveLegacyPins(legacy []Pin) error {
	if len(legacy) == 0 {
		return nil
	}
	candidates := make([]int, 0, len(f.Entries))
	seen := make(map[int]bool)
	for _, entry := range f.Entries {
		if !entry.Enabled || entry.Key == "" || entry.ID == f.AppID || seen[entry.ID] {
			continue
		}
		seen[entry.ID] = true
		candidates = append(candidates, entry.ID)
	}
	if len(candidates) != 1 {
		return fmt.Errorf("line %d: cannot infer depot for setManifestid without a depot ID", legacy[0].Line)
	}
	for _, pin := range legacy {
		pin.DepotID = candidates[0]
		f.Pins = append(f.Pins, pin)
	}
	return nil
}

func (f *File) firstKeyedID() int {
	for _, entry := range f.Entries {
		if entry.Enabled && entry.Key != "" {
			return entry.ID
		}
	}
	return 0
}

func headerBuildID(content string) string {
	for _, raw := range strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, "--") {
			break
		}
		if match := luaBuildCommentRe.FindStringSubmatch(line); match != nil {
			return match[1]
		}
	}
	return ""
}

func parseFileName(sourcePath string) (int, string) {
	base := filepath.Base(sourcePath)
	base = strings.TrimSuffix(base, filepath.Ext(base))
	match := fileRe.FindStringSubmatch(base)
	if match == nil {
		return 0, ""
	}
	appID, err := strconv.Atoi(match[1])
	if err != nil || appID <= 0 {
		return 0, ""
	}
	if match[2] == "" {
		return appID, ""
	}
	buildID, err := strconv.ParseUint(match[2], 10, 64)
	if err != nil || buildID == 0 {
		return appID, ""
	}
	return appID, strconv.FormatUint(buildID, 10)
}

// DepotKeys returns active keyed depot entries.
func (f *File) DepotKeys() map[int]string {
	keys := make(map[int]string, len(f.Entries))
	for _, entry := range f.Entries {
		if entry.Enabled && entry.Key != "" {
			keys[entry.ID] = entry.Key
		}
	}
	return keys
}

// ActivePins returns active manifest pins by depot ID.
func (f *File) ActivePins() map[int]string {
	pins := make(map[int]string, len(f.Pins))
	for _, pin := range f.Pins {
		if pin.Locked && pin.DepotID > 0 && pin.ManifestID != "" {
			pins[pin.DepotID] = pin.ManifestID
		}
	}
	return pins
}

// ExtraAppIDs returns active bare addappid entries, which represent DLC apps.
func (f *File) ExtraAppIDs() []int {
	ids := make([]int, 0, len(f.Entries))
	seen := make(map[int]bool)
	for _, entry := range f.Entries {
		if !entry.Enabled || entry.Key != "" || entry.ID == f.AppID || seen[entry.ID] {
			continue
		}
		seen[entry.ID] = true
		ids = append(ids, entry.ID)
	}
	return ids
}

// AppNames returns names for active bare addappid entries.
func (f *File) AppNames() map[int]string {
	names := make(map[int]string)
	for _, entry := range f.Entries {
		if !entry.Enabled || entry.Key != "" || entry.ID == f.AppID || entry.Name == "" {
			continue
		}
		names[entry.ID] = entry.Name
	}
	return names
}

// AppTokens returns active app tokens.
func (f *File) AppTokens() map[int]string {
	tokens := make(map[int]string, len(f.Tokens))
	for id, token := range f.Tokens {
		if id > 0 && token != "" {
			tokens[id] = token
		}
	}
	return tokens
}
