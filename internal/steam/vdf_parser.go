package steam

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"unicode"
)

type tokenType int

const (
	tokError tokenType = iota
	tokEOF
	tokString
	tokOpenBrace  // {
	tokCloseBrace // }
)

type vdfToken struct {
	typ  tokenType
	val  string
	line int
}

type vdfLexer struct {
	input []rune
	pos   int
	line  int
}

func newVDFLexer(s string) *vdfLexer {
	return &vdfLexer{
		input: []rune(s),
		pos:   0,
		line:  1,
	}
}

func (l *vdfLexer) nextToken() vdfToken {
	for l.pos < len(l.input) {
		r := l.input[l.pos]

		// Track line numbers
		if r == '\n' {
			l.line++
			l.pos++
			continue
		}

		// Skip whitespace
		if unicode.IsSpace(r) {
			l.pos++
			continue
		}

		// Comments: // to end of line
		if r == '/' && l.pos+1 < len(l.input) && l.input[l.pos+1] == '/' {
			l.pos += 2
			for l.pos < len(l.input) && l.input[l.pos] != '\n' {
				l.pos++
			}
			continue
		}

		// Braces
		if r == '{' {
			l.pos++
			return vdfToken{typ: tokOpenBrace, val: "{", line: l.line}
		}
		if r == '}' {
			l.pos++
			return vdfToken{typ: tokCloseBrace, val: "}", line: l.line}
		}

		// Quoted string
		if r == '"' {
			startLine := l.line
			l.pos++ // skip opening quote
			var sb strings.Builder
			for l.pos < len(l.input) {
				c := l.input[l.pos]
				if c == '\\' && l.pos+1 < len(l.input) {
					next := l.input[l.pos+1]
					switch next {
					case '"':
						sb.WriteRune('"')
						l.pos += 2
					case '\\':
						sb.WriteRune('\\')
						l.pos += 2
					case 'n':
						sb.WriteRune('\n')
						l.pos += 2
					case 't':
						sb.WriteRune('\t')
						l.pos += 2
					default:
						sb.WriteRune(c)
						sb.WriteRune(next)
						l.pos += 2
					}
					continue
				}
				if c == '"' {
					l.pos++ // skip closing quote
					return vdfToken{typ: tokString, val: sb.String(), line: startLine}
				}
				if c == '\n' {
					l.line++
				}
				sb.WriteRune(c)
				l.pos++
			}
			return vdfToken{typ: tokError, val: "unclosed quoted string", line: startLine}
		}

		// Bare unquoted string (e.g. numeric IDs or bare flags)
		startLine := l.line
		var sb strings.Builder
		for l.pos < len(l.input) {
			c := l.input[l.pos]
			if unicode.IsSpace(c) || c == '{' || c == '}' || c == '"' {
				break
			}
			if c == '/' && l.pos+1 < len(l.input) && l.input[l.pos+1] == '/' {
				break
			}
			sb.WriteRune(c)
			l.pos++
		}
		return vdfToken{typ: tokString, val: sb.String(), line: startLine}
	}

	return vdfToken{typ: tokEOF, val: "", line: l.line}
}

// VDFNode represents a KeyValues node: either a scalar key-value pair or a section with children.
type VDFNode struct {
	Key       string     `json:"key"`
	Value     string     `json:"value,omitempty"`
	Children  []*VDFNode `json:"children,omitempty"`
	IsSection bool       `json:"is_section"`
}

// FindChild returns the first child matching key (case-insensitive).
func (n *VDFNode) FindChild(key string) *VDFNode {
	for _, c := range n.Children {
		if strings.EqualFold(c.Key, key) {
			return c
		}
	}
	return nil
}

// Get traverses subkeys case-insensitively and returns the scalar value.
func (n *VDFNode) Get(subkeys ...string) string {
	curr := n
	for i, k := range subkeys {
		child := curr.FindChild(k)
		if child == nil {
			return ""
		}
		if i == len(subkeys)-1 {
			return child.Value
		}
		curr = child
	}
	return ""
}

// SetChild updates or appends a scalar key-value pair.
func (n *VDFNode) SetChild(key, value string) {
	for _, c := range n.Children {
		if strings.EqualFold(c.Key, key) && !c.IsSection {
			c.Value = value
			return
		}
	}
	n.Children = append(n.Children, &VDFNode{
		Key:       key,
		Value:     value,
		IsSection: false,
	})
}

// EnsureSection finds an existing child section or creates a new one.
func (n *VDFNode) EnsureSection(key string) *VDFNode {
	for _, c := range n.Children {
		if strings.EqualFold(c.Key, key) && c.IsSection {
			return c
		}
	}
	sec := &VDFNode{
		Key:       key,
		IsSection: true,
	}
	n.Children = append(n.Children, sec)
	return sec
}

// RemoveChild removes any child matching key (case-insensitive).
func (n *VDFNode) RemoveChild(key string) bool {
	idx := -1
	for i, c := range n.Children {
		if strings.EqualFold(c.Key, key) {
			idx = i
			break
		}
	}
	if idx != -1 {
		n.Children = append(n.Children[:idx], n.Children[idx+1:]...)
		return true
	}
	return false
}

// VDFDocument represents a parsed KeyValues / VDF document.
type VDFDocument struct {
	Roots []*VDFNode
}

// ParseVDF parses a Valve KeyValues text string into a VDFDocument.
func ParseVDF(s string) (*VDFDocument, error) {
	lex := newVDFLexer(s)
	doc := &VDFDocument{}

	for {
		tok := lex.nextToken()
		if tok.typ == tokEOF {
			break
		}
		if tok.typ == tokError {
			return nil, fmt.Errorf("line %d: %s", tok.line, tok.val)
		}
		if tok.typ != tokString {
			return nil, fmt.Errorf("line %d: expected key string, got %s", tok.line, tok.val)
		}

		key := tok.val
		next := lex.nextToken()

		if next.typ == tokOpenBrace {
			sec, err := parseVDFSection(lex, key)
			if err != nil {
				return nil, err
			}
			doc.Roots = append(doc.Roots, sec)
		} else if next.typ == tokString {
			doc.Roots = append(doc.Roots, &VDFNode{
				Key:       key,
				Value:     next.val,
				IsSection: false,
			})
		} else {
			return nil, fmt.Errorf("line %d: expected '{' or string value after key %q, got %s", next.line, key, next.val)
		}
	}

	return doc, nil
}

func parseVDFSection(lex *vdfLexer, secKey string) (*VDFNode, error) {
	node := &VDFNode{
		Key:       secKey,
		IsSection: true,
	}

	for {
		tok := lex.nextToken()
		if tok.typ == tokEOF {
			return nil, fmt.Errorf("unexpected EOF inside section %q", secKey)
		}
		if tok.typ == tokCloseBrace {
			return node, nil
		}
		if tok.typ == tokError {
			return nil, fmt.Errorf("line %d: %s", tok.line, tok.val)
		}
		if tok.typ != tokString {
			return nil, fmt.Errorf("line %d: expected key string or '}', got %s", tok.line, tok.val)
		}

		key := tok.val
		next := lex.nextToken()

		if next.typ == tokOpenBrace {
			childSec, err := parseVDFSection(lex, key)
			if err != nil {
				return nil, err
			}
			node.Children = append(node.Children, childSec)
		} else if next.typ == tokString {
			node.Children = append(node.Children, &VDFNode{
				Key:       key,
				Value:     next.val,
				IsSection: false,
			})
		} else {
			return nil, fmt.Errorf("line %d: expected '{' or string value after key %q, got %s", next.line, key, next.val)
		}
	}
}

// FindSection searches for a section matching the path hierarchy (case-insensitive).
func (doc *VDFDocument) FindSection(path ...string) *VDFNode {
	if len(path) == 0 {
		return nil
	}
	var curr *VDFNode
	for _, r := range doc.Roots {
		if strings.EqualFold(r.Key, path[0]) && r.IsSection {
			curr = r
			break
		}
	}
	if curr == nil {
		return nil
	}
	for _, p := range path[1:] {
		child := curr.FindChild(p)
		if child == nil || !child.IsSection {
			return nil
		}
		curr = child
	}
	return curr
}

// FindAppsSection locates the "apps" container section inside localconfig.vdf.
// Standard path: UserLocalConfigStore -> Software -> Valve -> Steam -> apps
func (doc *VDFDocument) FindAppsSection() *VDFNode {
	// Try standard path first
	if sec := doc.FindSection("UserLocalConfigStore", "Software", "Valve", "Steam", "apps"); sec != nil {
		return sec
	}

	// Fallback recursive search for "apps"
	var search func(n *VDFNode) *VDFNode
	search = func(n *VDFNode) *VDFNode {
		if strings.EqualFold(n.Key, "apps") && n.IsSection {
			return n
		}
		for _, c := range n.Children {
			if c.IsSection {
				if found := search(c); found != nil {
					return found
				}
			}
		}
		return nil
	}

	for _, r := range doc.Roots {
		if found := search(r); found != nil {
			return found
		}
	}
	return nil
}

// GetAppLaunchOptions retrieves the current LaunchOptions for an AppID.
func (doc *VDFDocument) GetAppLaunchOptions(appID int) (string, bool) {
	appsSec := doc.FindAppsSection()
	if appsSec == nil {
		return "", false
	}
	appIDStr := strconv.Itoa(appID)
	appSec := appsSec.FindChild(appIDStr)
	if appSec == nil || !appSec.IsSection {
		return "", false
	}
	for _, c := range appSec.Children {
		if strings.EqualFold(c.Key, "LaunchOptions") && !c.IsSection {
			return c.Value, true
		}
	}
	return "", false
}

// SetAppLaunchOptions sets or clears the LaunchOptions for an AppID.
// If newOpts is empty, the LaunchOptions entry is removed.
// Returns true if the document was modified.
func (doc *VDFDocument) SetAppLaunchOptions(appID int, newOpts string) bool {
	appsSec := doc.FindAppsSection()
	if appsSec == nil {
		// Ensure standard container path exists
		root := doc.FindSection("UserLocalConfigStore")
		if root == nil {
			root = &VDFNode{Key: "UserLocalConfigStore", IsSection: true}
			doc.Roots = append(doc.Roots, root)
		}
		sw := root.EnsureSection("Software")
		valve := sw.EnsureSection("Valve")
		stm := valve.EnsureSection("Steam")
		appsSec = stm.EnsureSection("apps")
	}

	appIDStr := strconv.Itoa(appID)
	appSec := appsSec.EnsureSection(appIDStr)

	if newOpts == "" {
		return appSec.RemoveChild("LaunchOptions")
	}

	cur, exists := doc.GetAppLaunchOptions(appID)
	if exists && cur == newOpts {
		return false // No change needed
	}

	appSec.SetChild("LaunchOptions", newOpts)
	return true
}

func escapeVDFString(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return s
}

func serializeNode(n *VDFNode, indent int) string {
	var sb strings.Builder
	ind := strings.Repeat("\t", indent)

	if n.IsSection {
		sb.WriteString(fmt.Sprintf("%s\"%s\"\n", ind, escapeVDFString(n.Key)))
		sb.WriteString(fmt.Sprintf("%s{\n", ind))
		for _, c := range n.Children {
			sb.WriteString(serializeNode(c, indent+1))
		}
		sb.WriteString(fmt.Sprintf("%s}\n", ind))
	} else {
		sb.WriteString(fmt.Sprintf("%s\"%s\"\t\t\"%s\"\n", ind, escapeVDFString(n.Key), escapeVDFString(n.Value)))
	}
	return sb.String()
}

// Serialize formats the VDFDocument into standard Valve KeyValues text representation.
func (doc *VDFDocument) Serialize() string {
	var sb strings.Builder
	for _, r := range doc.Roots {
		sb.WriteString(serializeNode(r, 0))
	}
	return sb.String()
}

// SaveWithBackup writes the document to path, creating an automatic .stm.bak copy first if the file exists.
func (doc *VDFDocument) SaveWithBackup(filePath string) error {
	if data, err := os.ReadFile(filePath); err == nil && len(data) > 0 {
		bakPath := filePath + ".stm.bak"
		_ = os.WriteFile(bakPath, data, 0644)
	}

	out := doc.Serialize()
	return os.WriteFile(filePath, []byte(out), 0644)
}
