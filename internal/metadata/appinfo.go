package metadata

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf16"

	"stm/internal/paths"
)

const (
	appInfoMagicV40 = 0x07564428
	appInfoMagicV41 = 0x07564429
)

type binaryVDFNode struct {
	children map[string]*binaryVDFNode
	value    string
	number   uint64
}

type appInfoParser struct {
	data    []byte
	pos     int
	strings []string
}

func appInfoPaths() []string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		home = os.Getenv("HOME")
	}

	candidates := make([]string, 0, 6)
	if configured := os.Getenv("STEAM_DIR"); configured != "" {
		candidates = append(candidates, filepath.Join(configured, "appcache", "appinfo.vdf"))
	}
	candidates = append(candidates,
		filepath.Join(paths.DataHome(), "Steam", "appcache", "appinfo.vdf"),
		filepath.Join(home, ".steam", "steam", "appcache", "appinfo.vdf"),
		filepath.Join(home, ".steam", "debian-installation", "appcache", "appinfo.vdf"),
		filepath.Join(home, ".var", "app", "com.valvesoftware.Steam", "data", "Steam", "appcache", "appinfo.vdf"),
	)
	return candidates
}

// ResolveAppNameFromAppInfo reads a title from Steam's local appinfo cache.
// It covers app IDs that have no store page, such as hidden DLC packages.
func ResolveAppNameFromAppInfo(appID int) string {
	if appID <= 0 {
		return ""
	}
	for _, path := range appInfoPaths() {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		if name := parseAppInfoName(data, appID); name != "" {
			return name
		}
	}
	return ""
}

func parseAppInfoName(data []byte, appID int) string {
	appInfo := parseAppInfoNode(data, appID)
	if appInfo == nil {
		return ""
	}
	common := appInfo.children["common"]
	if common == nil || common.children["name"] == nil {
		return ""
	}
	return strings.TrimSpace(common.children["name"].value)
}

func parseAppInfoNode(data []byte, appID int) *binaryVDFNode {
	if len(data) < 16 {
		return nil
	}
	magic := binary.LittleEndian.Uint32(data)
	v41 := magic == appInfoMagicV41
	if !v41 && magic != appInfoMagicV40 {
		return nil
	}

	parser := &appInfoParser{data: data}
	start := 8
	if v41 {
		tableOffset := binary.LittleEndian.Uint64(data[8:16])
		if tableOffset >= uint64(len(data)) {
			return nil
		}
		parser.pos = int(tableOffset) + 4
		parser.strings = parser.parseStringTable()
		start = 16
	}

	pos := start
	for pos+8 <= len(data) {
		id := binary.LittleEndian.Uint32(data[pos : pos+4])
		size := binary.LittleEndian.Uint32(data[pos+4 : pos+8])
		if id == 0 {
			return nil
		}
		if size < 60 || uint64(pos)+8+uint64(size) > uint64(len(data)) {
			return nil
		}
		end := pos + 8 + int(size)
		if int(id) == appID {
			parser.pos = pos + 68
			node, ok := parser.parseObject(0)
			if !ok || node == nil {
				return nil
			}
			return node.children["appinfo"]
		}
		pos = end
	}
	return nil
}

func (p *appInfoParser) parseStringTable() []string {
	count := int(binary.LittleEndian.Uint32(p.data[p.pos-4 : p.pos]))
	stringsOut := make([]string, 0, min(count, 1<<16))
	for i := 0; i < count && p.pos < len(p.data); i++ {
		value, ok := p.readCString()
		if !ok {
			break
		}
		stringsOut = append(stringsOut, value)
	}
	return stringsOut
}

func (p *appInfoParser) parseObject(depth int) (*binaryVDFNode, bool) {
	node := &binaryVDFNode{children: make(map[string]*binaryVDFNode)}
	if depth > 64 {
		return node, false
	}

	for p.pos < len(p.data) {
		kind := p.data[p.pos]
		p.pos++
		if kind == 0x08 {
			return node, true
		}

		key, ok := p.readKey()
		if !ok {
			return node, false
		}

		child := &binaryVDFNode{}
		switch kind {
		case 0x00:
			value, ok := p.parseObject(depth + 1)
			if !ok {
				return node, false
			}
			child = value
		case 0x01:
			value, ok := p.readCString()
			if !ok {
				return node, false
			}
			child.value = value
		case 0x02, 0x03, 0x04, 0x06:
			if p.pos+4 > len(p.data) {
				return node, false
			}
			child.number = uint64(binary.LittleEndian.Uint32(p.data[p.pos : p.pos+4]))
			p.pos += 4
		case 0x05:
			if _, ok := p.readWideString(); !ok {
				return node, false
			}
		case 0x07:
			if p.pos+8 > len(p.data) {
				return node, false
			}
			child.number = binary.LittleEndian.Uint64(p.data[p.pos : p.pos+8])
			p.pos += 8
		default:
			return node, false
		}
		node.children[key] = child
	}
	return node, true
}

func (p *appInfoParser) readKey() (string, bool) {
	if len(p.strings) > 0 {
		if p.pos+4 > len(p.data) {
			return "", false
		}
		index := binary.LittleEndian.Uint32(p.data[p.pos : p.pos+4])
		p.pos += 4
		if index >= uint32(len(p.strings)) {
			return "", false
		}
		return p.strings[index], true
	}
	return p.readCString()
}

func (p *appInfoParser) readCString() (string, bool) {
	end := bytes.IndexByte(p.data[p.pos:], 0)
	if end < 0 {
		return "", false
	}
	value := string(p.data[p.pos : p.pos+end])
	p.pos += end + 1
	return value, true
}

func (p *appInfoParser) readWideString() (string, bool) {
	for i := p.pos; i+1 < len(p.data); i += 2 {
		if p.data[i] == 0 && p.data[i+1] == 0 {
			value := make([]uint16, 0, (i-p.pos)/2)
			for j := p.pos; j+1 < i; j += 2 {
				value = append(value, binary.LittleEndian.Uint16(p.data[j:j+2]))
			}
			p.pos = i + 2
			return string(utf16.Decode(value)), true
		}
	}
	return "", false
}

func (p *appInfoParser) skip(count int) bool {
	if p.pos+count > len(p.data) {
		return false
	}
	p.pos += count
	return true
}
