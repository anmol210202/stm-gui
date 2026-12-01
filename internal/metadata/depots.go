package metadata

import (
	"os"
	"sort"
	"strconv"
	"strings"
)

// AppDepot describes a depot listed by Steam's appinfo cache.
type AppDepot struct {
	ID           int
	Role         string
	Size         int64
	Download     int64
	Branch       string
	OSList       []string
	Language     string
	Arch         string
	DLCAppID     int
	Shared       bool
	Blacklisted  bool
	DepotFromApp int
}

// NativeOn reports whether a depot is explicitly tagged for the given
// runtime.GOOS value. Depots with no OS tag return false.
func (d AppDepot) NativeOn(platform string) bool {
	platform = strings.ToLower(strings.TrimSpace(platform))
	for _, value := range d.OSList {
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "windows":
			if platform == "windows" {
				return true
			}
		case "linux":
			if platform == "linux" {
				return true
			}
		case "macos", "macosx":
			if platform == "darwin" {
				return true
			}
		case "android":
			if platform == "android" {
				return true
			}
		}
	}
	return false
}

// HasNativeBase reports whether the catalog contains a base depot explicitly
// tagged for the given runtime.GOOS value.
func HasNativeBase(depots []AppDepot, platform string) bool {
	for _, depot := range depots {
		if depot.Role == "base" && !depot.Blacklisted && depot.NativeOn(platform) {
			return true
		}
	}
	return false
}

// RunsOn reports whether a depot is usable on the given runtime.GOOS value.
// Windows depots are allowed on Linux because Steam Play/Proton runs them.
func (d AppDepot) RunsOn(platform string) bool {
	if len(d.OSList) == 0 {
		return true
	}
	platform = strings.ToLower(strings.TrimSpace(platform))
	for _, value := range d.OSList {
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "windows":
			if platform == "windows" || platform == "linux" {
				return true
			}
		case "linux":
			if platform == "linux" {
				return true
			}
		case "macos", "macosx":
			if platform == "darwin" {
				return true
			}
		case "android":
			if platform == "android" {
				return true
			}
		}
	}
	return false
}

// ResolveAppDepots reads depot metadata from Steam's local appinfo cache.
func ResolveAppDepots(appID int) []AppDepot {
	if appID <= 0 {
		return nil
	}
	for _, path := range appInfoPaths() {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		if depots := parseAppInfoDepots(data, appID); len(depots) > 0 {
			return depots
		}
	}
	return nil
}

func parseAppInfoDepots(data []byte, appID int) []AppDepot {
	appInfo := parseAppInfoNode(data, appID)
	if appInfo == nil {
		return nil
	}
	depots := appInfo.children["depots"]
	if depots == nil {
		return nil
	}

	ids := make([]int, 0, len(depots.children))
	byID := make(map[int]*binaryVDFNode, len(depots.children))
	for key, node := range depots.children {
		id, err := strconv.Atoi(strings.TrimSpace(key))
		if err != nil || id <= 0 || node == nil {
			continue
		}
		ids = append(ids, id)
		byID[id] = node
	}
	sort.Ints(ids)

	result := make([]AppDepot, 0, len(ids))
	for _, id := range ids {
		result = append(result, parseDepotNode(id, byID[id]))
	}
	return result
}

func parseDepotNode(id int, node *binaryVDFNode) AppDepot {
	depot := AppDepot{ID: id, Role: "base"}

	if node.children["sharedinstall"] != nil || node.children["depotfromapp"] != nil {
		depot.Role = "shared"
		depot.Shared = true
		depot.DepotFromApp = intNodeValue(node.children["depotfromapp"])
	}
	if dlcID := intNodeValue(node.children["dlcappid"]); dlcID > 0 {
		depot.Role = "dlc"
		depot.DLCAppID = dlcID
	}

	config := node.children["config"]
	if config != nil {
		depot.OSList = splitCSV(config.children["oslist"])
		depot.Language = nodeString(config.children["language"])
		depot.Arch = nodeString(config.children["osarch"])
	}

	manifests := node.children["manifests"]
	if manifests != nil {
		branch := "public"
		if manifests.children[branch] == nil {
			branch = ""
			keys := make([]string, 0, len(manifests.children))
			for key := range manifests.children {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			if len(keys) > 0 {
				branch = keys[0]
			}
		}
		if branch != "" {
			depot.Branch = branch
			if manifest := manifests.children[branch]; manifest != nil {
				depot.Size = int64NodeValue(manifest.children["size"])
				depot.Download = int64NodeValue(manifest.children["download"])
			}
		}
	}

	if depot.Role == "base" && depot.Branch == "" {
		depot.Role = "unknown"
	}
	return depot
}

func nodeString(node *binaryVDFNode) string {
	if node == nil {
		return ""
	}
	return strings.TrimSpace(node.value)
}

func intNodeValue(node *binaryVDFNode) int {
	return int(int64NodeValue(node))
}

func int64NodeValue(node *binaryVDFNode) int64 {
	if node == nil {
		return 0
	}
	if raw := strings.TrimSpace(node.value); raw != "" {
		value, err := strconv.ParseInt(raw, 10, 64)
		if err == nil {
			return value
		}
	}
	return int64(node.number)
}

func splitCSV(node *binaryVDFNode) []string {
	return splitCSVString(nodeString(node))
}

func splitCSVString(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	result := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			result = append(result, part)
		}
	}
	return result
}
