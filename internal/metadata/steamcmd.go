package metadata

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"stm/internal/paths"
	"stm/internal/steamcmd"
)

const (
	steamCMDCacheVersion = 1
	steamCMDCacheTTL     = 24 * time.Hour
)

type steamCMDCache struct {
	Version   int        `json:"version"`
	AppID     int        `json:"app_id"`
	FetchedAt int64      `json:"fetched_at"`
	Depots    []AppDepot `json:"depots"`
}

func steamCMDCachePath(appID int) string {
	return filepath.Join(paths.StateHome(), "stm", "steamcmd", strconv.Itoa(appID)+".json")
}

func loadSteamCMDCache(appID int) (*steamCMDCache, error) {
	data, err := os.ReadFile(steamCMDCachePath(appID))
	if err != nil {
		return nil, err
	}
	var cache steamCMDCache
	if err := json.Unmarshal(data, &cache); err != nil ||
		cache.Version != steamCMDCacheVersion ||
		cache.AppID != appID ||
		len(cache.Depots) == 0 {
		return nil, fmt.Errorf("invalid steamcmd cache")
	}
	return &cache, nil
}

func saveSteamCMDCache(appID int, depots []AppDepot) error {
	if appID <= 0 || len(depots) == 0 {
		return nil
	}
	path := steamCMDCachePath(appID)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(steamCMDCache{
		Version:   steamCMDCacheVersion,
		AppID:     appID,
		FetchedAt: time.Now().Unix(),
		Depots:    depots,
	}, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "steamcmd-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

// ResolveSteamCMDDepots returns cached SteamCMD depot metadata, refreshing it
// when the cache is missing, stale, or force is set.
func ResolveSteamCMDDepots(appID int, force bool) ([]AppDepot, error) {
	if appID <= 0 {
		return nil, fmt.Errorf("invalid app ID: %d", appID)
	}
	cache, _ := loadSteamCMDCache(appID)
	if cache != nil && !force && time.Since(time.Unix(cache.FetchedAt, 0)) < steamCMDCacheTTL {
		return cache.Depots, nil
	}

	data, err := steamcmd.Info(appID)
	if err != nil {
		if cache != nil {
			return cache.Depots, err
		}
		return nil, err
	}
	depots, err := parseSteamCMDDepots(appID, data)
	if err != nil {
		if cache != nil {
			return cache.Depots, err
		}
		return nil, err
	}
	if err := saveSteamCMDCache(appID, depots); err != nil {
		return depots, fmt.Errorf("steamcmd cache write failed: %w", err)
	}
	return depots, nil
}

func parseSteamCMDDepots(appID int, data []byte) ([]AppDepot, error) {
	parser := &textVDFParser{data: data}
	root, ok := parser.findAppObject(appID)
	if !ok {
		return nil, fmt.Errorf("steamcmd output did not contain appinfo for %d", appID)
	}
	depots := root.children["depots"]
	if depots == nil {
		return nil, fmt.Errorf("steamcmd appinfo for %d has no depots", appID)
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
	if len(result) == 0 {
		return nil, fmt.Errorf("steamcmd appinfo for %d has no usable depots", appID)
	}
	return result, nil
}

type textVDFParser struct {
	data []byte
	pos  int
}

func (p *textVDFParser) findAppObject(appID int) (*binaryVDFNode, bool) {
	needle := []byte(`"` + strconv.Itoa(appID) + `"`)
	search := 0
	for {
		idx := bytes.Index(p.data[search:], needle)
		if idx < 0 {
			return nil, false
		}
		start := search + idx + len(needle)
		pos := start
		for pos < len(p.data) && isVDFSpace(p.data[pos]) {
			pos++
		}
		if pos < len(p.data) && p.data[pos] == '{' {
			p.pos = pos
			return p.parseObject(0)
		}
		search = start
	}
}

func (p *textVDFParser) parseObject(depth int) (*binaryVDFNode, bool) {
	if depth > 64 {
		return nil, false
	}
	p.skipSpace()
	if p.pos >= len(p.data) || p.data[p.pos] != '{' {
		return nil, false
	}
	p.pos++
	node := &binaryVDFNode{children: make(map[string]*binaryVDFNode)}
	for {
		p.skipSpace()
		if p.pos >= len(p.data) {
			return nil, false
		}
		if p.data[p.pos] == '}' {
			p.pos++
			return node, true
		}
		key, ok := p.readValue()
		if !ok {
			return nil, false
		}
		p.skipSpace()
		if p.pos >= len(p.data) {
			return nil, false
		}
		if p.data[p.pos] == '{' {
			child, ok := p.parseObject(depth + 1)
			if !ok {
				return nil, false
			}
			node.children[key] = child
			continue
		}
		value, ok := p.readValue()
		if !ok {
			return nil, false
		}
		node.children[key] = &binaryVDFNode{value: value}
	}
}

func (p *textVDFParser) readValue() (string, bool) {
	p.skipSpace()
	if p.pos >= len(p.data) {
		return "", false
	}
	if p.data[p.pos] == '"' {
		p.pos++
		var b strings.Builder
		for p.pos < len(p.data) {
			ch := p.data[p.pos]
			p.pos++
			if ch == '"' {
				return b.String(), true
			}
			if ch == '\\' && p.pos < len(p.data) {
				next := p.data[p.pos]
				p.pos++
				switch next {
				case 'n':
					b.WriteByte('\n')
				case 't':
					b.WriteByte('\t')
				case 'r':
					b.WriteByte('\r')
				default:
					b.WriteByte(next)
				}
				continue
			}
			b.WriteByte(ch)
		}
		return "", false
	}
	start := p.pos
	for p.pos < len(p.data) && !isVDFSpace(p.data[p.pos]) && p.data[p.pos] != '{' && p.data[p.pos] != '}' {
		p.pos++
	}
	if start == p.pos {
		return "", false
	}
	return string(p.data[start:p.pos]), true
}

func (p *textVDFParser) skipSpace() {
	for p.pos < len(p.data) && isVDFSpace(p.data[p.pos]) {
		p.pos++
	}
}

func isVDFSpace(ch byte) bool {
	return ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n'
}
