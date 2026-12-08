package install

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"stm/internal/filelock"
)

type yamlElementType int

const (
	elemComment yamlElementType = iota
	elemBlank
	elemScalar
	elemMapHeader
	elemMapEntry
	elemListEntry
)

type yamlElement struct {
	typ    yamlElementType
	raw    string
	key    string
	val    string
	parent string
}

type scalarDefault struct {
	key   string
	value string
}

// SLSConfigManager parses, validates, and manipulates SLSsteam's config.yaml with schema safety.
type SLSConfigManager struct {
	elements []*yamlElement
}

var standardScalarDefaults = []scalarDefault{
	{"DisableFamilyShareLock", "yes"},
	{"UseWhitelist", "no"},
	{"DisableCloud", "no"},
	{"DisableUpdates", "yes"},
	{"MaxSchemaTries", "10"},
	{"WarnHashMissmatch", "no"},
	{"NotifyInit", "yes"},
	{"API", "yes"},
	{"Plugins", "no"},
	{"SafeMode", "no"},
	{"FakeName", `""`},
	{"FakeEmail", `""`},
	{"FakeWalletBalance", "0"},
	{"LogLevels", "0xff"},
	{"DumpClientInterfaces", "no"},
	{"ExtendedLogging", "no"},
}

var standardSectionKeys = []string{
	"AppIds",
	"AdditionalApps",
	"DlcData",
	"DenuvoGames",
	"LaunchOptions",
	"FakeOffline",
	"DepotBlacklist",
	"FakeAppIds",
	"ManifestIds",
	"AppTokens",
	"CDKeys",
	"IdleStatus",
	"GameTitles",
	"SubscriptionTimestamps",
	"SteamIdOverride",
}

func scalarDefaultFor(key string) (string, bool) {
	for _, def := range standardScalarDefaults {
		if strings.EqualFold(def.key, key) {
			return def.value, true
		}
	}
	return "", false
}

func isStandardSectionKey(key string) bool {
	for _, section := range standardSectionKeys {
		if strings.EqualFold(section, key) {
			return true
		}
	}
	return false
}

// ParseSLSConfig parses a SLSsteam config.yaml string into a managed schema document.
func ParseSLSConfig(content string) *SLSConfigManager {
	mgr := &SLSConfigManager{}
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")

	currentParent := ""
	ignoringNestedScalarChildren := false

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)

		if trimmed == "" {
			mgr.elements = append(mgr.elements, &yamlElement{
				typ: elemBlank,
				raw: line,
			})
			continue
		}

		if strings.HasPrefix(trimmed, "#") {
			mgr.elements = append(mgr.elements, &yamlElement{
				typ: elemComment,
				raw: line,
			})
			continue
		}

		if strings.HasPrefix(trimmed, "- ") {
			itemVal := strings.TrimSpace(strings.TrimPrefix(trimmed, "- "))
			mgr.elements = append(mgr.elements, &yamlElement{
				typ:    elemListEntry,
				raw:    line,
				val:    itemVal,
				parent: currentParent,
			})
			continue
		}

		if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
			if ignoringNestedScalarChildren {
				continue
			}
			colonIdx := strings.Index(trimmed, ":")
			if colonIdx > 0 {
				key := strings.TrimSpace(trimmed[:colonIdx])
				val := strings.TrimSpace(trimmed[colonIdx+1:])
				mgr.elements = append(mgr.elements, &yamlElement{
					typ:    elemMapEntry,
					raw:    line,
					key:    key,
					val:    val,
					parent: currentParent,
				})
			} else {
				mgr.elements = append(mgr.elements, &yamlElement{
					typ:    elemComment,
					raw:    line,
					parent: currentParent,
				})
			}
			continue
		}

		ignoringNestedScalarChildren = false
		colonIdx := strings.Index(trimmed, ":")
		if colonIdx <= 0 {
			mgr.elements = append(mgr.elements, &yamlElement{
				typ: elemComment,
				raw: line,
			})
			continue
		}

		key := strings.TrimSpace(trimmed[:colonIdx])
		val := strings.TrimSpace(trimmed[colonIdx+1:])

		if isStandardSectionKey(key) {
			currentParent = key
			mgr.elements = append(mgr.elements, &yamlElement{
				typ: elemMapHeader,
				raw: fmt.Sprintf("%s:", key),
				key: key,
			})
			continue
		}

		if defaultValue, isScalar := scalarDefaultFor(key); isScalar {
			if val == "" {
				ignoringNestedScalarChildren = true
				val = defaultValue
			}
			currentParent = ""
			mgr.elements = append(mgr.elements, &yamlElement{
				typ: elemScalar,
				raw: fmt.Sprintf("%s: %s", key, val),
				key: key,
				val: val,
			})
			continue
		}

		if val == "" || strings.HasPrefix(val, "#") {
			currentParent = key
			mgr.elements = append(mgr.elements, &yamlElement{
				typ: elemMapHeader,
				raw: fmt.Sprintf("%s:", key),
				key: key,
			})
			continue
		}

		currentParent = ""
		mgr.elements = append(mgr.elements, &yamlElement{
			typ: elemScalar,
			raw: line,
			key: key,
			val: val,
		})
	}

	return mgr
}

// GetScalar returns the value of a top-level scalar configuration key.
func (m *SLSConfigManager) GetScalar(key string) (string, bool) {
	for _, e := range m.elements {
		if e.typ == elemScalar && strings.EqualFold(e.key, key) {
			return e.val, true
		}
	}
	return "", false
}

func (m *SLSConfigManager) setScalar(key, val string) bool {
	cleaned := make([]*yamlElement, 0, len(m.elements)+1)
	kept := false
	changed := false

	for _, e := range m.elements {
		if e.typ == elemScalar && strings.EqualFold(e.key, key) {
			if kept {
				changed = true
				continue
			}
			if e.val != val {
				e.val = val
				e.raw = fmt.Sprintf("%s: %s", key, val)
				changed = true
			}
			kept = true
		}
		cleaned = append(cleaned, e)
	}

	m.elements = cleaned
	if kept {
		return changed
	}

	m.elements = append(m.elements, &yamlElement{
		typ: elemScalar,
		raw: fmt.Sprintf("%s: %s", key, val),
		key: key,
		val: val,
	})
	return true
}

// SetScalar sets or appends a top-level scalar key, keeping one definition per key.
func (m *SLSConfigManager) SetScalar(key, val string) {
	_ = m.setScalar(key, val)
}

// GetLaunchOption returns the configured launch options for an AppID under LaunchOptions:.
func (m *SLSConfigManager) GetLaunchOption(appID int) (string, bool) {
	appIDStr := strconv.Itoa(appID)
	for _, e := range m.elements {
		if e.typ == elemMapEntry && strings.EqualFold(e.parent, "LaunchOptions") && e.key == appIDStr {
			val := e.val
			if strings.HasPrefix(val, `"`) && strings.HasSuffix(val, `"`) {
				val = strings.Trim(val, `"`)
				val = strings.ReplaceAll(val, `\"`, `"`)
			}
			return val, true
		}
	}
	return "", false
}

// SetLaunchOption updates or adds a launch option strictly under LaunchOptions:.
// Returns true if document was changed.
func (m *SLSConfigManager) SetLaunchOption(appID int, opts string) bool {
	if opts == "" {
		return m.RemoveLaunchOption(appID)
	}

	appIDStr := strconv.Itoa(appID)
	escapedVal := fmt.Sprintf("%q", opts)
	formattedRaw := fmt.Sprintf("  %s: %s", appIDStr, escapedVal)

	cleaned := make([]*yamlElement, 0, len(m.elements)+1)
	kept := false
	changed := false

	for _, e := range m.elements {
		if e.typ == elemMapEntry && strings.EqualFold(e.parent, "LaunchOptions") && e.key == appIDStr {
			if kept {
				changed = true
				continue
			}
			if e.val != escapedVal {
				e.val = escapedVal
				e.raw = formattedRaw
				changed = true
			}
			kept = true
		}
		cleaned = append(cleaned, e)
	}

	m.elements = cleaned
	if kept {
		return changed
	}

	headerIdx := -1
	for i, e := range m.elements {
		if e.typ == elemMapHeader && strings.EqualFold(e.key, "LaunchOptions") {
			headerIdx = i
			break
		}
	}

	newElem := &yamlElement{
		typ:    elemMapEntry,
		raw:    formattedRaw,
		key:    appIDStr,
		val:    escapedVal,
		parent: "LaunchOptions",
	}

	if headerIdx != -1 {
		newElems := make([]*yamlElement, 0, len(m.elements)+1)
		newElems = append(newElems, m.elements[:headerIdx+1]...)
		newElems = append(newElems, newElem)
		newElems = append(newElems, m.elements[headerIdx+1:]...)
		m.elements = newElems
		return true
	}

	m.elements = append(m.elements,
		&yamlElement{typ: elemBlank, raw: ""},
		&yamlElement{typ: elemMapHeader, raw: "LaunchOptions:", key: "LaunchOptions"},
		newElem,
	)
	return true
}

// RemoveLaunchOption removes every entry for an AppID strictly from LaunchOptions:.
func (m *SLSConfigManager) RemoveLaunchOption(appID int) bool {
	appIDStr := strconv.Itoa(appID)
	cleaned := make([]*yamlElement, 0, len(m.elements))
	removed := false

	for _, e := range m.elements {
		if e.typ == elemMapEntry && strings.EqualFold(e.parent, "LaunchOptions") && e.key == appIDStr {
			removed = true
			continue
		}
		cleaned = append(cleaned, e)
	}

	if removed {
		m.elements = cleaned
	}
	return removed
}

func (m *SLSConfigManager) dedupeMapHeaders() bool {
	cleaned := make([]*yamlElement, 0, len(m.elements))
	seen := make(map[string]bool)
	changed := false

	for _, e := range m.elements {
		if e.typ == elemMapHeader {
			key := strings.ToLower(e.key)
			if seen[key] {
				changed = true
				continue
			}
			seen[key] = true
		}
		cleaned = append(cleaned, e)
	}

	m.elements = cleaned
	return changed
}

var obsoleteConfigKeys = map[string]bool{
	"achievements":                true,
	"achievementownerid":          true,
	"achievementowners":           true,
	"asyncprovision":              true,
	"autofilterlist":              true,
	"autoupdateapps":              true,
	"disableparentalrestrictions": true,
	"donate":                      true,
	"injectalladvertiseddlc":      true,
	"loglevel":                    true,
	"maxmanagedapps":              true,
	"notifications":               true,
	"patterncache":                true,
	"playnotownedgames":           true,
	"syncunlockedappids":          true,
}

func (m *SLSConfigManager) dropObsoleteKeys() bool {
	cleaned := make([]*yamlElement, 0, len(m.elements))
	dropping := ""
	changed := false

	for _, e := range m.elements {
		if e.typ == elemMapHeader || e.typ == elemScalar {
			dropping = ""
			if obsoleteConfigKeys[strings.ToLower(e.key)] {
				dropping = strings.ToLower(e.key)
				changed = true
				continue
			}
		}
		if dropping != "" {
			if e.typ == elemBlank || e.typ == elemComment {
				continue
			}
			if e.parent != "" && strings.EqualFold(e.parent, dropping) {
				continue
			}
			dropping = ""
		}
		cleaned = append(cleaned, e)
	}

	m.elements = cleaned
	return changed
}

func (m *SLSConfigManager) normalizeAdditionalApps() bool {
	changed := false
	for _, e := range m.elements {
		if e.typ != elemMapEntry || !strings.EqualFold(e.parent, "AdditionalApps") {
			continue
		}
		id, err := strconv.Atoi(e.key)
		if err != nil {
			continue
		}
		e.typ = elemListEntry
		e.key = ""
		e.val = strconv.Itoa(id)
		e.raw = fmt.Sprintf("- %s", e.val)
		changed = true
	}
	return changed
}

func (m *SLSConfigManager) ensureMapEntry(section, key, val string) bool {
	for _, e := range m.elements {
		if e.typ == elemMapEntry && strings.EqualFold(e.parent, section) && strings.EqualFold(e.key, key) {
			return false
		}
	}

	entry := &yamlElement{
		typ:    elemMapEntry,
		raw:    fmt.Sprintf("  %s: %s", key, val),
		key:    key,
		val:    val,
		parent: section,
	}
	for i, e := range m.elements {
		if e.typ == elemMapHeader && strings.EqualFold(e.key, section) {
			updated := make([]*yamlElement, 0, len(m.elements)+1)
			updated = append(updated, m.elements[:i+1]...)
			updated = append(updated, entry)
			updated = append(updated, m.elements[i+1:]...)
			m.elements = updated
			return true
		}
	}

	m.elements = append(m.elements,
		&yamlElement{typ: elemBlank, raw: ""},
		&yamlElement{typ: elemMapHeader, raw: section + ":", key: section},
		entry,
	)
	return true
}

// EnsureStandardSchema checks, normalizes, and backfills supported configuration keys.
func (m *SLSConfigManager) EnsureStandardSchema() (added []string) {
	m.dropObsoleteKeys()
	m.normalizeAdditionalApps()

	changedSet := make(map[string]bool)

	for _, def := range standardScalarDefaults {
		value, exists := m.GetScalar(def.key)
		forceDefault := def.key == "API" || def.key == "DisableUpdates"
		if !exists || (forceDefault && value != def.value) {
			m.setScalar(def.key, def.value)
			changedSet[def.key] = true
		}
	}

	if m.dedupeMapHeaders() {
		for _, e := range m.elements {
			if e.typ == elemMapHeader {
				changedSet[e.key] = true
			}
		}
	}

	presentMaps := make(map[string]bool)
	for _, e := range m.elements {
		if e.typ == elemMapHeader {
			presentMaps[strings.ToLower(e.key)] = true
		}
	}
	for _, section := range standardSectionKeys {
		if !presentMaps[strings.ToLower(section)] {
			m.elements = append(m.elements, &yamlElement{
				typ: elemMapHeader,
				raw: fmt.Sprintf("%s:", section),
				key: section,
			})
			changedSet[section] = true
		}
	}

	if m.ensureMapEntry("IdleStatus", "AppId", "0") {
		changedSet["IdleStatus"] = true
	}
	if m.ensureMapEntry("IdleStatus", "Title", `""`) {
		changedSet["IdleStatus"] = true
	}

	for _, def := range standardScalarDefaults {
		if changedSet[def.key] {
			added = append(added, def.key)
		}
	}
	for _, section := range standardSectionKeys {
		if changedSet[section] {
			added = append(added, section)
		}
	}

	return added
}

// Serialize converts the document back into a clean YAML string.
func (m *SLSConfigManager) Serialize() string {
	var sb strings.Builder
	for i, e := range m.elements {
		sb.WriteString(e.raw)
		if i < len(m.elements)-1 || e.raw != "" {
			sb.WriteString("\n")
		}
	}
	return sb.String()
}

// SaveWithBackup saves the YAML to disk, creating an automatic .stm.bak copy first if file exists.
func (m *SLSConfigManager) SaveWithBackup(filePath string) error {
	return filelock.WithLock(filePath, func() error {
		if data, err := os.ReadFile(filePath); err == nil && len(data) > 0 {
			bakPath := filePath + ".stm.bak"
			_ = writeFileAtomic(bakPath, data, 0644)
		}

		content := m.Serialize()
		return writeFileAtomic(filePath, []byte(content), 0644)
	})
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".stm-config-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if err := tmp.Chmod(perm); err != nil {
		cleanup()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

func appIDEntryMatches(e *yamlElement, section, appIDStr string) bool {
	return strings.EqualFold(e.parent, section) && e.typ == elemListEntry && e.val == appIDStr
}

// AddAppID adds an AppID as a "- AppID" entry under a section.
// Returns true if document was changed.
func (m *SLSConfigManager) AddAppID(section string, appID int) bool {
	appIDStr := strconv.Itoa(appID)

	cleaned := make([]*yamlElement, 0, len(m.elements))
	kept := false
	changed := false

	for _, e := range m.elements {
		if appIDEntryMatches(e, section, appIDStr) {
			if kept {
				changed = true
				continue
			}
			kept = true
		}
		cleaned = append(cleaned, e)
	}

	m.elements = cleaned
	if kept {
		return changed
	}

	newElem := &yamlElement{
		typ:    elemListEntry,
		raw:    fmt.Sprintf("- %s", appIDStr),
		val:    appIDStr,
		parent: section,
	}

	headerIdx := -1
	for i, e := range m.elements {
		if e.typ == elemMapHeader && strings.EqualFold(e.key, section) {
			headerIdx = i
			break
		}
	}

	if headerIdx != -1 {
		insertIdx := headerIdx + 1
		for i := headerIdx + 1; i < len(m.elements); i++ {
			if strings.EqualFold(m.elements[i].parent, section) {
				insertIdx = i + 1
			}
		}
		newElems := make([]*yamlElement, 0, len(m.elements)+1)
		newElems = append(newElems, m.elements[:insertIdx]...)
		newElems = append(newElems, newElem)
		newElems = append(newElems, m.elements[insertIdx:]...)
		m.elements = newElems
		return true
	}

	m.elements = append(m.elements,
		&yamlElement{typ: elemBlank, raw: ""},
		&yamlElement{typ: elemMapHeader, raw: fmt.Sprintf("%s:", section), key: section},
		newElem,
	)
	return true
}

// RemoveAppID removes every AppID entry from a section. Returns true if anything was removed.
func (m *SLSConfigManager) RemoveAppID(section string, appID int) bool {
	appIDStr := strconv.Itoa(appID)
	cleaned := make([]*yamlElement, 0, len(m.elements))
	removed := false

	for _, e := range m.elements {
		if appIDEntryMatches(e, section, appIDStr) {
			removed = true
			continue
		}
		cleaned = append(cleaned, e)
	}

	if removed {
		m.elements = cleaned
	}
	return removed
}

// GetAppIDs retrieves all AppIDs listed under a section.
func (m *SLSConfigManager) GetAppIDs(section string) []int {
	var res []int
	for _, e := range m.elements {
		if !strings.EqualFold(e.parent, section) {
			continue
		}
		valStr := ""
		if e.typ == elemListEntry {
			valStr = e.val
		} else if e.typ == elemMapEntry {
			valStr = e.key
		}
		if id, err := strconv.Atoi(valStr); err == nil && id > 0 {
			res = append(res, id)
		}
	}
	return res
}

func (m *SLSConfigManager) useWhiteList() bool {
	value, ok := m.GetScalar("UseWhitelist")
	if !ok {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "yes", "true", "1", "on":
		return true
	default:
		return false
	}
}

// SyncUnlockedAppIDs keeps AdditionalApps authoritative in blacklist mode.
// Mirroring an unlocked parent into AppIds would exclude its DLC children.
func (m *SLSConfigManager) SyncUnlockedAppIDs() int {
	if !m.useWhiteList() {
		removed := 0
		for _, appID := range m.GetAppIDs("AdditionalApps") {
			if m.RemoveAppID("AppIds", appID) {
				removed++
			}
		}
		return removed
	}

	added := 0
	for _, appID := range m.GetAppIDs("AppIds") {
		if m.AddAppID("AdditionalApps", appID) {
			added++
		}
	}
	for _, appID := range m.GetAppIDs("AdditionalApps") {
		if m.AddAppID("AppIds", appID) {
			added++
		}
	}
	return added
}

// SetMapEntry sets a key-value entry under a section header, keeping one definition per key.
func (m *SLSConfigManager) SetMapEntry(section, key, val string) bool {
	formattedRaw := fmt.Sprintf("  %s: %s", key, val)

	cleaned := make([]*yamlElement, 0, len(m.elements)+1)
	kept := false
	changed := false

	for _, e := range m.elements {
		if e.typ == elemMapEntry && strings.EqualFold(e.parent, section) && strings.EqualFold(e.key, key) {
			if kept {
				changed = true
				continue
			}
			if e.val != val {
				e.val = val
				e.raw = formattedRaw
				changed = true
			}
			kept = true
		}
		cleaned = append(cleaned, e)
	}

	m.elements = cleaned
	if kept {
		return changed
	}

	headerIdx := -1
	for i, e := range m.elements {
		if e.typ == elemMapHeader && strings.EqualFold(e.key, section) {
			headerIdx = i
			break
		}
	}

	newElem := &yamlElement{
		typ:    elemMapEntry,
		raw:    formattedRaw,
		key:    key,
		val:    val,
		parent: section,
	}

	if headerIdx != -1 {
		newElems := make([]*yamlElement, 0, len(m.elements)+1)
		newElems = append(newElems, m.elements[:headerIdx+1]...)
		newElems = append(newElems, newElem)
		newElems = append(newElems, m.elements[headerIdx+1:]...)
		m.elements = newElems
		return true
	}

	m.elements = append(m.elements,
		&yamlElement{typ: elemBlank, raw: ""},
		&yamlElement{typ: elemMapHeader, raw: fmt.Sprintf("%s:", section), key: section},
		newElem,
	)
	return true
}

// RemoveMapEntry removes every entry for a key from a section.
func (m *SLSConfigManager) RemoveMapEntry(section, key string) bool {
	cleaned := make([]*yamlElement, 0, len(m.elements))
	removed := false

	for _, e := range m.elements {
		if e.typ == elemMapEntry && strings.EqualFold(e.parent, section) && strings.EqualFold(e.key, key) {
			removed = true
			continue
		}
		cleaned = append(cleaned, e)
	}

	if removed {
		m.elements = cleaned
	}
	return removed
}

// GetMapEntry gets a value for a key under a section.
func (m *SLSConfigManager) GetMapEntry(section, key string) (string, bool) {
	for _, e := range m.elements {
		if e.typ == elemMapEntry && strings.EqualFold(e.parent, section) && strings.EqualFold(e.key, key) {
			return e.val, true
		}
	}
	return "", false
}

// GetMapEntries retrieves all key-value entries under a section.
func (m *SLSConfigManager) GetMapEntries(section string) map[string]string {
	res := make(map[string]string)
	for _, e := range m.elements {
		if e.typ == elemMapEntry && strings.EqualFold(e.parent, section) {
			res[e.key] = e.val
		}
	}
	return res
}

// GetDLCData returns the DLC id-to-name map for a parent AppID.
func (m *SLSConfigManager) GetDLCData(parentID int) map[int]string {
	data := m.readDLCData()
	if names, ok := data[parentID]; ok {
		return names
	}
	return make(map[int]string)
}

// SetDLCData replaces the DLC list for a parent AppID while preserving other parents.
func (m *SLSConfigManager) SetDLCData(parentID int, dlcNames map[int]string) bool {
	if parentID <= 0 {
		return false
	}

	existing := m.readDLCData()
	desired := make(map[int]map[int]string, len(existing)+1)
	for id, names := range existing {
		desired[id] = cloneDLCNames(names)
	}
	if len(dlcNames) == 0 {
		delete(desired, parentID)
	} else {
		names := make(map[int]string, len(dlcNames))
		for id, name := range dlcNames {
			if id > 0 {
				names[id] = strings.TrimSpace(name)
			}
		}
		desired[parentID] = names
	}
	if sameDLCData(existing, desired) {
		return false
	}

	headerIdx := -1
	for i, e := range m.elements {
		if e.typ == elemMapHeader && strings.EqualFold(e.key, "DlcData") {
			headerIdx = i
			break
		}
	}
	if headerIdx == -1 {
		m.elements = append(m.elements,
			&yamlElement{typ: elemBlank, raw: ""},
			&yamlElement{typ: elemMapHeader, raw: "DlcData:", key: "DlcData"},
		)
		headerIdx = len(m.elements) - 1
	}

	sectionEnd := len(m.elements)
	for i := headerIdx + 1; i < len(m.elements); i++ {
		if m.elements[i].typ == elemMapHeader || m.elements[i].typ == elemScalar {
			sectionEnd = i
			break
		}
	}

	parents := make([]int, 0, len(desired))
	for id := range desired {
		parents = append(parents, id)
	}
	sort.Ints(parents)

	section := make([]*yamlElement, 0, len(parents)*2)
	for _, id := range parents {
		names := desired[id]
		if len(names) == 0 {
			continue
		}
		section = append(section, &yamlElement{
			typ:    elemMapEntry,
			raw:    fmt.Sprintf("  %d:", id),
			key:    strconv.Itoa(id),
			val:    "",
			parent: "DlcData",
		})
		childIDs := make([]int, 0, len(names))
		for childID := range names {
			childIDs = append(childIDs, childID)
		}
		sort.Ints(childIDs)
		for _, childID := range childIDs {
			formatted := strconv.Quote(names[childID])
			section = append(section, &yamlElement{
				typ:    elemMapEntry,
				raw:    fmt.Sprintf("    %d: %s", childID, formatted),
				key:    strconv.Itoa(childID),
				val:    names[childID],
				parent: "DlcData",
			})
		}
	}

	next := make([]*yamlElement, 0, len(m.elements)+len(section))
	next = append(next, m.elements[:headerIdx+1]...)
	next = append(next, section...)
	next = append(next, m.elements[sectionEnd:]...)
	m.elements = next
	return true
}

func (m *SLSConfigManager) readDLCData() map[int]map[int]string {
	data := make(map[int]map[int]string)
	inSection := false
	parentID := 0
	parentIndent := -1

	for _, e := range m.elements {
		if e.typ == elemMapHeader || e.typ == elemScalar {
			inSection = e.typ == elemMapHeader && strings.EqualFold(e.key, "DlcData")
			parentID = 0
			parentIndent = -1
			continue
		}
		if !inSection || e.typ != elemMapEntry || !strings.EqualFold(e.parent, "DlcData") {
			continue
		}
		id, err := strconv.Atoi(e.key)
		if err != nil || id <= 0 {
			continue
		}
		indent := yamlIndent(e.raw)
		if parentIndent < 0 {
			parentIndent = indent
		}
		if indent <= parentIndent {
			parentID = id
			if _, ok := data[id]; !ok {
				data[id] = make(map[int]string)
			}
			continue
		}
		if parentID <= 0 {
			continue
		}
		if _, ok := data[parentID]; !ok {
			data[parentID] = make(map[int]string)
		}
		data[parentID][id] = yamlScalarText(e.val)
	}
	return data
}

func yamlIndent(raw string) int {
	indent := 0
	for indent < len(raw) && (raw[indent] == ' ' || raw[indent] == '\t') {
		indent++
	}
	return indent
}

func yamlScalarText(val string) string {
	if len(val) < 2 {
		return val
	}
	if val[0] == '"' && val[len(val)-1] == '"' {
		if unquoted, err := strconv.Unquote(val); err == nil {
			return unquoted
		}
	}
	if val[0] == '\'' && val[len(val)-1] == '\'' {
		return val[1 : len(val)-1]
	}
	return val
}

func cloneDLCNames(names map[int]string) map[int]string {
	clone := make(map[int]string, len(names))
	for id, name := range names {
		clone[id] = name
	}
	return clone
}

func sameDLCData(a, b map[int]map[int]string) bool {
	if len(a) != len(b) {
		return false
	}
	for id, names := range a {
		other, ok := b[id]
		if !ok || len(names) != len(other) {
			return false
		}
		for childID, name := range names {
			if other[childID] != name {
				return false
			}
		}
	}
	return true
}
