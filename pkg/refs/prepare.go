package refs

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"path"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/ifc7/ifc/pkg/plugins/contract"
	"github.com/ifc7/ifc/pkg/spec"
)

// PrepareOptions configures Prepare.
type PrepareOptions struct {
	// Root is the project root. Nothing outside it is read.
	Root fs.FS
	// SpecPath is the document's path inside Root, slash separated.
	SpecPath string
	// Owned maps the path of each owned file to the name of its interface.
	Owned map[string]string
	// Hosts are the hub hosts a hub URL may name.
	Hosts []string
}

// OwnedLink is a reference to another owned interface whose hub URL is not known yet.
type OwnedLink struct {
	Pointer   string `json:"pointer"`   // where the $ref sits in the prepared document
	Interface string `json:"interface"` // name of the owned interface
	Fragment  string `json:"fragment"`  // as written after the #, for example /$defs/Address
}

// Prepared is a document ready to be stored and pushed.
type Prepared struct {
	// Doc has every file that is not an owned interface bundled into it. References to owned
	// interfaces still read as they were written until Link fills them in.
	Doc []byte
	// Links are the references to owned interfaces still to be filled in.
	Links []OwnedLink
	// Hub are the hub references already in the document. They are checked by the hub.
	Hub []Ref
}

// Prepare gets a document ready for the hub. It rejects external URLs and references that leave
// Root, checks local references, bundles files that are not owned interfaces into the document,
// and records references to owned interfaces as links for Link to fill in once those interfaces
// have hub URLs. Hub URLs are left alone. It reads only from opts.Root and never touches the
// network. All problems are returned together as an *UnresolvedError.
func Prepare(doc []byte, typ contract.InterfaceType, opts PrepareOptions) (Prepared, error) {
	root, err := parse(doc)
	if err != nil {
		return Prepared{}, err
	}
	scan := ScanOptions{Hosts: opts.Hosts}
	all, err := Scan(doc, scan)
	if err != nil {
		return Prepared{}, err
	}
	var problems []Problem
	var hub []Ref
	for _, r := range all {
		switch r.Kind {
		case KindExternal:
			problems = append(problems, problem(r, "external URLs are not supported; copy the content into the project or publish it as a hub interface"))
		case KindLocal:
			if reason := checkLocal(root, r.Value); reason != "" {
				problems = append(problems, problem(r, reason))
			}
		case KindHub:
			hub = append(hub, r)
		}
	}
	b := &builder{
		opts: ResolveOptions{Hosts: opts.Hosts}, rootTyp: typ, rootDial: dialect(typ, root), rootNode: root,
		dest: map[string]*yaml.Node{}, names: map[string]map[string]bool{},
		copied: map[copyKey]string{}, origins: map[string]Origin{}, problems: problems,
		files:   &fileSource{fsys: opts.Root, owned: opts.Owned, docs: map[string]*docCtx{}},
		keepHub: true,
	}
	rctx := &docCtx{root: root, base: baseURL(root), typ: typ, dialect: b.rootDial, path: opts.SpecPath}
	b.walkRoot(rctx)
	if len(b.problems) > 0 {
		sort.SliceStable(b.problems, func(i, j int) bool { return b.problems[i].Line < b.problems[j].Line })
		return Prepared{}, &UnresolvedError{Problems: dedupe(b.problems)}
	}
	out := doc
	if len(b.copied) > 0 {
		if out, err = encode(doc, root); err != nil {
			return Prepared{}, err
		}
	}
	return Prepared{Doc: out, Links: b.links, Hub: hub}, nil
}

// fileSource reads the project's files for Prepare.
type fileSource struct {
	fsys  fs.FS
	owned map[string]string
	docs  map[string]*docCtx
}

// load returns the parsed file at p, or an error that says why it can't be used.
func (f *fileSource) load(p string) (*docCtx, error) {
	if d, ok := f.docs[p]; ok {
		return d, nil
	}
	raw, err := fs.ReadFile(f.fsys, p)
	if err != nil {
		return nil, fmt.Errorf("cannot read %s: %w", p, errors.Unwrap(err))
	}
	typ, err := spec.Detect(raw)
	if err != nil {
		return nil, fmt.Errorf("%s is not an OpenAPI or JSON Schema document: %w", p, err)
	}
	node, err := parse(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", p, err)
	}
	base := path.Base(p)
	d := &docCtx{
		root: node, base: baseURL(node), typ: typ, dialect: dialect(typ, node), path: p,
		rev: "file:" + p, name: strings.TrimSuffix(base, path.Ext(base)),
	}
	f.docs[p] = d
	return d, nil
}

// followFile handles a relative file reference. A reference from the root document to an owned
// interface is recorded as a link and returns "" (the reference is left as written); any other
// file is bundled and the pointer of the copy is returned.
func (b *builder) followFile(from *docCtx, ref Ref, isRoot bool, stack []string) (string, bool) {
	pathPart, frag, _ := strings.Cut(ref.Value, "#")
	pathPart, err := url.PathUnescape(pathPart)
	if err != nil || pathPart == "" {
		b.fail("malformed file reference")
		return "", false
	}
	if strings.HasPrefix(pathPart, "/") {
		b.fail("reference leaves the project: " + pathPart)
		return "", false
	}
	target := path.Join(path.Dir(from.path), pathPart)
	if !fs.ValidPath(target) {
		b.fail("reference leaves the project: " + pathPart)
		return "", false
	}
	decoded, err := url.PathUnescape(frag)
	if err != nil || (decoded != "" && !strings.HasPrefix(decoded, "/")) {
		b.fail("only JSON Pointer fragments are supported, not #" + frag)
		return "", false
	}
	tc, err := b.files.load(target)
	if err != nil {
		b.fail(err.Error())
		return "", false
	}
	if name, owned := b.files.owned[target]; owned {
		if !isRoot {
			b.fail(fmt.Sprintf("%s is an owned interface; a bundled file cannot link to it", target))
			return "", false
		}
		if tc.dialect != b.rootDial {
			b.fail(fmt.Sprintf("%s uses %s but this document uses %s", target, tc.dialect, b.rootDial))
			return "", false
		}
		if decoded != "" {
			if _, ok := lookup(tc.root, decoded); !ok {
				b.fail(fmt.Sprintf("no such location in %s: %s", target, decoded))
				return "", false
			}
		} else if tc.typ != contract.InterfaceTypeJSONSchema {
			b.fail("a reference to a whole OpenAPI document is not supported; name a component")
			return "", false
		}
		b.links = append(b.links, OwnedLink{Pointer: ref.Pointer, Interface: name, Fragment: frag})
		return "", true
	}
	if tc.dialect != b.rootDial {
		b.fail(fmt.Sprintf("%s uses %s but this document uses %s", target, tc.dialect, b.rootDial))
		return "", false
	}
	return b.copyFrag(tc, decoded, stack)
}

// Link fills in the owned links of p. urls maps an owned interface's name to its hub URL
// without fragment; each link becomes that URL followed by its fragment. It is an error for a
// linked interface to have no URL. The text is changed only where the references are, so key
// order, comments and format survive.
func Link(p Prepared, urls map[string]string) ([]byte, error) {
	if len(p.Links) == 0 {
		return p.Doc, nil
	}
	root, err := parse(p.Doc)
	if err != nil {
		return nil, err
	}
	type edit struct {
		node *yaml.Node
		val  string
	}
	var edits []edit
	for _, l := range p.Links {
		u, ok := urls[l.Interface]
		if !ok || u == "" {
			return nil, fmt.Errorf("no hub URL for interface %q (linked at %s)", l.Interface, l.Pointer)
		}
		n, ok := lookup(root, l.Pointer)
		if !ok || n.Kind != yaml.ScalarNode {
			return nil, fmt.Errorf("no reference at %s", l.Pointer)
		}
		val := u
		if l.Fragment != "" {
			val += "#" + l.Fragment
		}
		edits = append(edits, edit{n, val})
	}
	if out, ok := patchScalars(p.Doc, func(add func(n *yaml.Node, val string)) {
		for _, e := range edits {
			add(e.node, e.val)
		}
	}); ok {
		return out, nil
	}
	for _, e := range edits {
		e.node.Value = e.val
	}
	return encode(p.Doc, root)
}

// patchScalars rewrites scalar values in place in the source text. It reports false when a value
// is not found where the parser said it was, so the caller can fall back to re-encoding.
func patchScalars(doc []byte, collect func(add func(n *yaml.Node, val string))) ([]byte, bool) {
	type patch struct {
		off, n int
		text   string
	}
	lineStart := []int{0}
	for i, c := range doc {
		if c == '\n' {
			lineStart = append(lineStart, i+1)
		}
	}
	var patches []patch
	ok := true
	collect(func(n *yaml.Node, val string) {
		if n.Line < 1 || n.Line > len(lineStart) {
			ok = false
			return
		}
		off := lineStart[n.Line-1] + n.Column - 1
		var old, text string
		switch n.Style {
		case yaml.DoubleQuotedStyle:
			old, text = jsonString(n.Value), jsonString(val)
		case yaml.SingleQuotedStyle:
			old, text = "'"+strings.ReplaceAll(n.Value, "'", "''")+"'", "'"+strings.ReplaceAll(val, "'", "''")+"'"
		default:
			old, text = n.Value, val
			if strings.ContainsAny(val, "#:{}[],&*!|>'\"%@`") || strings.TrimSpace(val) != val {
				if !strings.Contains(val, "://") || strings.ContainsAny(val, " ") {
					text = jsonString(val)
				}
			}
		}
		if off < 0 || off+len(old) > len(doc) || string(doc[off:off+len(old)]) != old {
			ok = false
			return
		}
		patches = append(patches, patch{off, len(old), text})
	})
	if !ok {
		return nil, false
	}
	sort.Slice(patches, func(i, j int) bool { return patches[i].off > patches[j].off })
	out := append([]byte(nil), doc...)
	for _, p := range patches {
		out = append(out[:p.off], append([]byte(p.text), out[p.off+p.n:]...)...)
	}
	return out, true
}

func jsonString(s string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return strings.TrimRight(buf.String(), "\n")
}
