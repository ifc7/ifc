// Package refs classifies and checks the $ref values of OpenAPI and JSON Schema documents.
//
// Every $ref is exactly one of four kinds: a reference inside the document (KindLocal), a
// reference to another file (KindFile), a reference to an interface on the hub (KindHub), or a
// reference to anything else (KindExternal). The package never reads a file or touches the
// network; it only inspects the document text it is given.
package refs

import (
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Kind is the classification of a $ref.
type Kind int

const (
	// KindLocal is a reference to a location inside the document ("#/components/schemas/X").
	KindLocal Kind = iota + 1
	// KindFile is a relative reference to another file ("schemas.json#/$defs/X").
	KindFile
	// KindHub is a reference to an interface on one of the accepted hub hosts.
	KindHub
	// KindExternal is an absolute URL that is not a hub URL for an accepted host.
	KindExternal
)

func (k Kind) String() string {
	switch k {
	case KindLocal:
		return "local"
	case KindFile:
		return "file"
	case KindHub:
		return "hub"
	case KindExternal:
		return "external"
	default:
		return "unknown"
	}
}

// Ref is one $ref found in a document.
type Ref struct {
	Pointer string  // JSON Pointer of the $ref key in the document
	Line    int     // 1-based line of the $ref value
	Value   string  // as written
	Kind    Kind    //
	Hub     *HubURL // set for KindHub
}

// ScanOptions configures Scan and Check.
type ScanOptions struct {
	// Hosts are the hub hosts a hub URL may name (for example "ifc7.dev" or "localhost:8080").
	Hosts []string
}

// Scan returns every $ref in doc (JSON or YAML) in document order, classified.
//
// Relative values are resolved against the document's $id (JSON Schema) or $self (OpenAPI) when
// that is an absolute URL, so a document that names itself by a hub URL can refer to a sibling
// by relative path. A fragment-only reference is always local.
func Scan(doc []byte, opts ScanOptions) ([]Ref, error) {
	root, err := parse(doc)
	if err != nil {
		return nil, err
	}
	base := baseURL(root)
	var out []Ref
	var walk func(n *yaml.Node, ptr string, depth int)
	walk = func(n *yaml.Node, ptr string, depth int) {
		if depth > maxDepth {
			return
		}
		switch n.Kind {
		case yaml.MappingNode:
			for i := 0; i+1 < len(n.Content); i += 2 {
				k, v := n.Content[i], n.Content[i+1]
				p := ptr + "/" + escape(k.Value)
				if k.Value == "$ref" && v.Kind == yaml.ScalarNode {
					out = append(out, classify(p, v, base, opts))
					continue
				}
				walk(v, p, depth+1)
			}
		case yaml.SequenceNode:
			for i, c := range n.Content {
				walk(c, ptr+"/"+strconv.Itoa(i), depth+1)
			}
		}
	}
	walk(root, "", 0)
	return out, nil
}

const maxDepth = 512

func classify(ptr string, v *yaml.Node, base *url.URL, opts ScanOptions) Ref {
	r := Ref{Pointer: ptr, Line: v.Line, Value: v.Value}
	val := v.Value
	if strings.HasPrefix(val, "#") {
		r.Kind = KindLocal
		return r
	}
	u, err := url.Parse(val)
	if err != nil {
		// Unparseable values can't be anything the hub understands.
		r.Kind = KindExternal
		return r
	}
	if base != nil {
		abs := base.ResolveReference(u)
		if sameDocument(abs, base) {
			r.Kind = KindLocal
			return r
		}
		if !u.IsAbs() {
			u, val = abs, abs.String()
		}
	}
	if u.IsAbs() || u.Host != "" {
		if h, ok := ParseHubURL(val, opts.Hosts); ok {
			r.Kind, r.Hub = KindHub, &h
			return r
		}
		r.Kind = KindExternal
		return r
	}
	r.Kind = KindFile
	return r
}

func sameDocument(a, b *url.URL) bool {
	x, y := *a, *b
	x.Fragment, y.Fragment = "", ""
	return x.String() == y.String()
}

// baseURL returns the document's own absolute URL from $id or $self, or nil.
func baseURL(root *yaml.Node) *url.URL {
	if root.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(root.Content); i += 2 {
		k, v := root.Content[i], root.Content[i+1]
		if (k.Value == "$id" || k.Value == "$self") && v.Kind == yaml.ScalarNode {
			if u, err := url.Parse(v.Value); err == nil && u.IsAbs() && u.Host != "" {
				return u
			}
		}
	}
	return nil
}

// Problem is one reference that cannot be accepted.
type Problem struct {
	Pointer string `json:"pointer"`
	Line    int    `json:"line"`
	Value   string `json:"value"`
	Reason  string `json:"reason"`
}

func (p Problem) String() string {
	return fmt.Sprintf("line %d  %s  %s", p.Line, p.Value, p.Reason)
}

// ErrUnresolved is matched by errors.Is for any *UnresolvedError.
var ErrUnresolved = errors.New("unresolved references")

// UnresolvedError lists every reference that was rejected, so they can all be fixed at once.
type UnresolvedError struct {
	Problems []Problem `json:"problems"`
}

func (e *UnresolvedError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d unresolved reference", len(e.Problems))
	if len(e.Problems) != 1 {
		b.WriteString("s")
	}
	for _, p := range e.Problems {
		b.WriteString("\n  " + p.String())
	}
	return b.String()
}

// Is reports whether target is ErrUnresolved.
func (e *UnresolvedError) Is(target error) bool { return target == ErrUnresolved }

// Check rejects every reference the hub will not store: relative file references, external
// URLs and local references whose target is missing from the document. Hub URLs are accepted;
// whether they resolve is decided later. It returns an *UnresolvedError listing all problems in
// document order, or nil.
func Check(doc []byte, opts ScanOptions) error {
	root, err := parse(doc)
	if err != nil {
		return err
	}
	refs, err := Scan(doc, opts)
	if err != nil {
		return err
	}
	var problems []Problem
	for _, r := range refs {
		reason := ""
		switch r.Kind {
		case KindFile:
			reason = "reference to a file is not supported; link an interface on the hub or bundle the file into this document"
		case KindExternal:
			reason = "external URLs are not supported; copy the content into this document or publish it as a hub interface"
		case KindLocal:
			reason = checkLocal(root, r.Value)
		}
		if reason != "" {
			problems = append(problems, Problem{Pointer: r.Pointer, Line: r.Line, Value: r.Value, Reason: reason})
		}
	}
	if len(problems) == 0 {
		return nil
	}
	sort.SliceStable(problems, func(i, j int) bool { return problems[i].Line < problems[j].Line })
	return &UnresolvedError{Problems: problems}
}

// checkLocal returns a reason when the pointer fragment of a local ref does not exist in root.
// Fragments that are not JSON Pointers (plain-name anchors) can't be checked and are accepted.
func checkLocal(root *yaml.Node, value string) string {
	frag := strings.TrimPrefix(value, "#")
	if frag == "" {
		return ""
	}
	if dec, err := url.PathUnescape(frag); err == nil {
		frag = dec
	} else {
		return "malformed reference fragment"
	}
	if !strings.HasPrefix(frag, "/") {
		return ""
	}
	if _, ok := lookup(root, frag); !ok {
		return "no such location in this document: " + frag
	}
	return ""
}

// lookup follows a JSON Pointer through a YAML node tree.
func lookup(n *yaml.Node, ptr string) (*yaml.Node, bool) {
	for _, seg := range strings.Split(ptr[1:], "/") {
		seg = strings.ReplaceAll(strings.ReplaceAll(seg, "~1", "/"), "~0", "~")
		n = deref(n)
		switch n.Kind {
		case yaml.MappingNode:
			var next *yaml.Node
			for i := 0; i+1 < len(n.Content); i += 2 {
				if n.Content[i].Value == seg {
					next = n.Content[i+1]
					break
				}
			}
			if next == nil {
				return nil, false
			}
			n = next
		case yaml.SequenceNode:
			i, err := strconv.Atoi(seg)
			if err != nil || i < 0 || i >= len(n.Content) || (len(seg) > 1 && seg[0] == '0') {
				return nil, false
			}
			n = n.Content[i]
		default:
			return nil, false
		}
	}
	return n, true
}

func deref(n *yaml.Node) *yaml.Node {
	for i := 0; n.Kind == yaml.AliasNode && n.Alias != nil && i < 64; i++ {
		n = n.Alias
	}
	return n
}

func parse(doc []byte) (*yaml.Node, error) {
	var root yaml.Node
	if err := yaml.Unmarshal(doc, &root); err != nil {
		return nil, fmt.Errorf("parse document: %w", err)
	}
	if root.Kind == yaml.DocumentNode && len(root.Content) > 0 {
		return root.Content[0], nil
	}
	return &root, nil
}

func escape(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "~", "~0"), "/", "~1")
}
