package gitops

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

// Path is a key in a values file, one segment per level: services.api.tag
// is {"services", "api", "tag"}.
type Path []string

var (
	segmentRE = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	yqPathRE  = regexp.MustCompile(`^(\."[A-Za-z0-9_-]+")+$`)
)

// ParsePath reads a path as waas plan writes it, a yq path of quoted
// segments: ."services"."api-staging"."tag".
func ParsePath(yq string) (Path, error) {
	if !yqPathRE.MatchString(yq) {
		return nil, fmt.Errorf("%q is not a yq path of quoted segments (.\"services\".\"api\")", yq)
	}
	return Path(strings.Split(strings.Trim(yq, `."`), `"."`)), nil
}

// String is p as a yq path.
func (p Path) String() string {
	var b strings.Builder
	for _, s := range p {
		b.WriteString(`."`)
		b.WriteString(s)
		b.WriteString(`"`)
	}
	return b.String()
}

// Dotted is p as the services file writes it: services.api.tag.
func (p Path) Dotted() string { return strings.Join(p, ".") }

// Doc is a values file: its bytes, edited in place. An edit replaces only
// the bytes of the value it changes, or inserts the lines of a field that is
// not there, so comments, quoting, order, anchors and blank lines stay as
// they were.
type Doc struct {
	raw  []byte
	root *yaml.Node
}

// Parse reads raw, a values file: one YAML document whose top is a mapping.
func Parse(raw []byte) (*Doc, error) {
	d := &Doc{raw: raw}
	if err := d.parse(); err != nil {
		return nil, err
	}
	return d, nil
}

func (d *Doc) parse() error {
	var n yaml.Node
	dec := yaml.NewDecoder(bytes.NewReader(d.raw))
	if err := dec.Decode(&n); err != nil {
		return fmt.Errorf("invalid YAML: %w", err)
	}
	var more yaml.Node
	if err := dec.Decode(&more); err == nil {
		return errors.New("more than one YAML document")
	}
	if len(n.Content) != 1 || n.Content[0].Kind != yaml.MappingNode {
		return errors.New("the top of a values file must be a mapping")
	}
	d.root = n.Content[0]
	return nil
}

// Bytes is the file as edited.
func (d *Doc) Bytes() []byte { return d.raw }

// Has reports whether p is in the file, whatever its value.
func (d *Doc) Has(p Path) bool {
	n, _ := d.lookup(p)
	return n != nil
}

// Get is the text at p; ok is false when p is not there. A value that is not
// text (a mapping or a list) is an error.
func (d *Doc) Get(p Path) (value string, ok bool, err error) {
	n, _ := d.lookup(p)
	if n == nil {
		return "", false, nil
	}
	if n.Kind == yaml.AliasNode {
		n = n.Alias
	}
	if n.Kind != yaml.ScalarNode {
		return "", true, fmt.Errorf("%s is not a value but a %s", p.Dotted(), kindName(n.Kind))
	}
	if n.Tag == "!!null" {
		return "", true, nil
	}
	return n.Value, true, nil
}

// lookup finds p, following aliases. It returns the node (nil when absent)
// and the nodes on the way: the deepest mapping reached, at index len-1.
func (d *Doc) lookup(p Path) (*yaml.Node, []*yaml.Node) {
	n := d.root
	way := []*yaml.Node{n}
	for _, seg := range p {
		if n.Kind == yaml.AliasNode {
			n = n.Alias
		}
		if n.Kind != yaml.MappingNode {
			return nil, way
		}
		var next *yaml.Node
		for i := 0; i+1 < len(n.Content); i += 2 {
			if n.Content[i].Value == seg {
				next = n.Content[i+1]
			}
		}
		if next == nil {
			return nil, way
		}
		n = next
		way = append(way, n)
	}
	return n, way
}

// Set writes value at p as text. An existing value keeps its quoting where
// value allows; a missing field, and missing mappings above it, are added as
// the first entries of the deepest mapping that is there. A value shared
// through an anchor or reached through an alias is refused: changing it
// would change the other places too.
func (d *Doc) Set(p Path, value string) error {
	if len(p) == 0 {
		return errors.New("an empty path")
	}
	for _, seg := range p {
		if !segmentRE.MatchString(seg) {
			return fmt.Errorf("%q: segments are letters, digits, _ and -", p.Dotted())
		}
	}
	before, err := decodeAny(d.raw)
	if err != nil {
		return err
	}

	n, way := d.lookup(p)
	for _, w := range way {
		if w.Kind == yaml.AliasNode || w.Anchor != "" {
			return fmt.Errorf("%s is shared through the anchor %q: edit it there", p.Dotted(), w.Anchor+w.Value)
		}
	}
	var edited []byte
	inFlow := false
	for _, w := range way[:len(way)-1] {
		inFlow = inFlow || w.Style&yaml.FlowStyle != 0
	}
	if n != nil {
		edited, err = d.replace(n, value, inFlow)
	} else {
		edited, err = d.insert(way[len(way)-1], p[len(way)-1:], value)
	}
	if err != nil {
		return fmt.Errorf("%s: %w", p.Dotted(), err)
	}

	// The edit must change p and nothing else.
	after, err := decodeAny(edited)
	if err != nil {
		return fmt.Errorf("%s: the edit broke the file: %w", p.Dotted(), err)
	}
	setAny(before, p, value)
	if !reflect.DeepEqual(before, after) {
		return fmt.Errorf("%s: the edit would change more than the value; nothing was written", p.Dotted())
	}
	old := d.raw
	d.raw = edited
	if err := d.parse(); err != nil {
		d.raw = old
		return err
	}
	return nil
}

// replace puts value in the place of n's text; inFlow says n is inside an
// inline mapping or list, where , ] and } end a plain value.
func (d *Doc) replace(n *yaml.Node, value string, inFlow bool) ([]byte, error) {
	if n.Kind != yaml.ScalarNode {
		return nil, fmt.Errorf("holds a %s, not a value", kindName(n.Kind))
	}
	if n.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0 || strings.Contains(n.Value, "\n") {
		return nil, errors.New("holds a multi-line value, which waas doesn't edit")
	}
	if n.Tag == "!!null" && n.Value == "" {
		// "key:" with nothing after it has no text to replace.
		return nil, errors.New("is empty: give it a value first")
	}
	start, err := d.offset(n.Line, n.Column)
	if err != nil {
		return nil, err
	}
	end := tokenEnd(d.raw, start, n.Style, inFlow)
	token := quote(value, n.Style)
	if inFlow && n.Style == 0 && strings.ContainsAny(value, ",[]{}") {
		token = doubleQuoted(value)
	}
	out := make([]byte, 0, len(d.raw)+len(token))
	out = append(out, d.raw[:start]...)
	out = append(out, token...)
	return append(out, d.raw[end:]...), nil
}

// insert adds rest, then value, as the first entries of m.
func (d *Doc) insert(m *yaml.Node, rest Path, value string) ([]byte, error) {
	if m.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("is missing, and what it goes under is a %s", kindName(m.Kind))
	}
	if m.Style&yaml.FlowStyle != 0 || len(m.Content) == 0 {
		return nil, errors.New("is missing, and the mapping it goes in is written inline ({...}): add it by hand once")
	}
	first := m.Content[0]
	start, err := d.offset(first.Line, 1)
	if err != nil {
		return nil, err
	}
	indent := strings.Repeat(" ", first.Column-1)
	var b strings.Builder
	for i, seg := range rest {
		b.WriteString(indent)
		b.WriteString(strings.Repeat("  ", i))
		b.WriteString(seg)
		b.WriteString(":")
		if i == len(rest)-1 {
			b.WriteString(" ")
			b.WriteString(quote(value, 0))
		}
		b.WriteString("\n")
	}
	out := make([]byte, 0, len(d.raw)+b.Len())
	out = append(out, d.raw[:start]...)
	out = append(out, b.String()...)
	return append(out, d.raw[start:]...), nil
}

// offset is the byte offset of line and column, both from 1, columns
// counted in characters.
func (d *Doc) offset(line, column int) (int, error) {
	off := 0
	for l := 1; l < line; l++ {
		i := bytes.IndexByte(d.raw[off:], '\n')
		if i < 0 {
			return 0, fmt.Errorf("line %d is past the end", line)
		}
		off += i + 1
	}
	for c := 1; c < column; c++ {
		_, size := utf8.DecodeRune(d.raw[off:])
		if size == 0 {
			return 0, fmt.Errorf("column %d is past the end of line %d", column, line)
		}
		off += size
	}
	return off, nil
}

// tokenEnd is where the scalar starting at start ends: past its closing
// quote, or for a plain one before any comment and trailing space, and
// inside an inline mapping or list (inFlow) before , ] or }.
func tokenEnd(raw []byte, start int, style yaml.Style, inFlow bool) int {
	switch {
	case style&yaml.DoubleQuotedStyle != 0:
		for i := start + 1; i < len(raw); i++ {
			switch raw[i] {
			case '\\':
				i++
			case '"':
				return i + 1
			}
		}
	case style&yaml.SingleQuotedStyle != 0:
		for i := start + 1; i < len(raw); i++ {
			if raw[i] == '\'' {
				if i+1 < len(raw) && raw[i+1] == '\'' {
					i++
					continue
				}
				return i + 1
			}
		}
	}
	end := start
	for end < len(raw) && raw[end] != '\n' && raw[end] != '\r' {
		if raw[end] == '#' && end > start && (raw[end-1] == ' ' || raw[end-1] == '\t') {
			break
		}
		if inFlow && (raw[end] == ',' || raw[end] == ']' || raw[end] == '}') {
			break
		}
		end++
	}
	for end > start && (raw[end-1] == ' ' || raw[end-1] == '\t') {
		end--
	}
	return end
}

// quote writes value in style: quoted as before, or plain when YAML reads
// it back as the same text, else double-quoted.
func quote(value string, style yaml.Style) string {
	switch {
	case style&yaml.SingleQuotedStyle != 0:
		return "'" + strings.ReplaceAll(value, "'", "''") + "'"
	case style&yaml.DoubleQuotedStyle != 0:
		return doubleQuoted(value)
	case plainSafe(value):
		return value
	}
	return doubleQuoted(value)
}

func doubleQuoted(value string) string {
	b, _ := json.Marshal(value)
	return string(b)
}

// plainSafe reports whether value, written plain, reads back as that text.
func plainSafe(value string) bool {
	if value == "" || strings.ContainsAny(value, "\n\r\t#") || strings.TrimSpace(value) != value {
		return false
	}
	var n yaml.Node
	if err := yaml.Unmarshal([]byte("v: "+value), &n); err != nil || len(n.Content) != 1 {
		return false
	}
	m := n.Content[0]
	if len(m.Content) != 2 {
		return false
	}
	v := m.Content[1]
	return v.Kind == yaml.ScalarNode && v.Tag == "!!str" && v.Value == value
}

func decodeAny(raw []byte) (any, error) {
	var v any
	if err := yaml.Unmarshal(raw, &v); err != nil {
		return nil, fmt.Errorf("invalid YAML: %w", err)
	}
	return v, nil
}

// setAny sets p to value in v, decoded YAML, adding mappings on the way.
func setAny(v any, p Path, value string) {
	m, ok := v.(map[string]any)
	if !ok {
		return
	}
	for _, seg := range p[:len(p)-1] {
		next, ok := m[seg].(map[string]any)
		if !ok {
			next = map[string]any{}
			m[seg] = next
		}
		m = next
	}
	m[p[len(p)-1]] = value
}

func kindName(k yaml.Kind) string {
	switch k {
	case yaml.MappingNode:
		return "mapping"
	case yaml.SequenceNode:
		return "list"
	case yaml.ScalarNode:
		return "value"
	case yaml.AliasNode:
		return "alias"
	}
	return "document"
}
