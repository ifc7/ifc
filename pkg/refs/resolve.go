package refs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/ifc7/ifc/pkg/plugins/contract"
)

// Resolve checks every reference in doc, resolves each distinct hub URL once through r, records
// what they resolved to in a lock, and builds the self-contained copy of the document.
//
// All problems are collected: a local ref with no target, a file or external ref, a hub URL
// that is not found or not readable, a fragment missing from its target, a dependency cycle,
// or a dialect mismatch. They are returned together as an *UnresolvedError and nothing else is
// returned. An error from r that is not ErrNotFound or ErrForbidden aborts with that error.
func Resolve(ctx context.Context, doc []byte, typ contract.InterfaceType, r Resolver, opts ResolveOptions) (*Result, error) {
	root, err := parse(doc)
	if err != nil {
		return nil, err
	}
	var problems []Problem
	if err := Check(doc, ScanOptions{Hosts: opts.Hosts}); err != nil {
		var ue *UnresolvedError
		if !errors.As(err, &ue) {
			return nil, err
		}
		problems = ue.Problems
	}
	refs, err := Scan(doc, ScanOptions{Hosts: opts.Hosts})
	if err != nil {
		return nil, err
	}
	var lock Lock
	cache := map[string]Target{}
	seen := map[string]bool{}
	for _, ref := range refs {
		if ref.Kind != KindHub || seen[ref.Hub.URL()] {
			continue
		}
		seen[ref.Hub.URL()] = true
		t, err := r.Resolve(ctx, *ref.Hub)
		switch {
		case errors.Is(err, ErrNotFound):
			problems = append(problems, problem(ref, reasonOf(err, ErrNotFound, "interface or release not found")))
			continue
		case errors.Is(err, ErrForbidden):
			problems = append(problems, problem(ref, reasonOf(err, ErrForbidden, "not permitted to read this interface")))
			continue
		case err != nil:
			return nil, fmt.Errorf("resolve %s: %w", ref.Hub.URL(), err)
		}
		cache[t.RevisionID] = t
		lock.add(LockEntry{
			URL: ref.Hub.URL(), InterfaceID: t.InterfaceID, RevisionID: t.RevisionID,
			Release: t.Release, Floating: ref.Hub.Floating(), SHA256: checksum(t.Spec),
		})
	}
	return build(ctx, doc, root, typ, lock, &fetcher{rr: r, cache: cache}, opts, false, problems)
}

// ResolveLocked rebuilds the resolved copy from a stored lock. It only looks revisions up by
// ID, so "latest" is never resolved again and the same lock always yields the same bytes. A
// missing lock entry, a revision whose checksum changed, or a revision that can no longer be
// read is an error wrapping ErrLockMismatch (or the lookup error) naming the dependency.
func ResolveLocked(ctx context.Context, doc []byte, typ contract.InterfaceType, lock Lock, r RevisionResolver) (*Result, error) {
	return ResolveLockedWith(ctx, doc, typ, lock, r, ResolveOptions{})
}

// ResolveLockedWith is ResolveLocked with options (hub hosts are required to recognise hub URLs).
func ResolveLockedWith(ctx context.Context, doc []byte, typ contract.InterfaceType, lock Lock, r RevisionResolver, opts ResolveOptions) (*Result, error) {
	root, err := parse(doc)
	if err != nil {
		return nil, err
	}
	res, err := build(ctx, doc, root, typ, lock, &fetcher{rr: r, cache: map[string]Target{}}, opts, true, nil)
	return res, err
}

// reasonOf is base, followed by the detail the resolver wrapped its sentinel error with.
func reasonOf(err, sentinel error, base string) string {
	if rest, ok := strings.CutPrefix(err.Error(), sentinel.Error()+": "); ok && rest != "" {
		return base + ": " + rest
	}
	return base
}

func problem(r Ref, reason string) Problem {
	return Problem{Pointer: r.Pointer, Line: r.Line, Value: r.Value, Reason: reason}
}

// fetcher looks up and verifies targets by lock entry, caching by revision ID.
type fetcher struct {
	rr    RevisionResolver
	cache map[string]Target
}

func (f *fetcher) get(ctx context.Context, e LockEntry) (Target, error) {
	t, ok := f.cache[e.RevisionID]
	if !ok {
		var err error
		if t, err = f.rr.ResolveRevision(ctx, e.RevisionID); err != nil {
			return Target{}, fmt.Errorf("dependency %s: %w", e.URL, err)
		}
		f.cache[e.RevisionID] = t
	}
	if checksum(t.Spec) != e.SHA256 {
		return Target{}, fmt.Errorf("%w: dependency %s revision %s has changed", ErrLockMismatch, e.URL, e.RevisionID)
	}
	return t, nil
}

// docCtx is one document being copied from: the root or a target.
type docCtx struct {
	root    *yaml.Node
	base    *url.URL
	lock    Lock
	typ     contract.InterfaceType
	dialect string
	id      string // revision ID; "" for the root document
	path    string // Prepare: the file's path inside the project root; "" for hub documents
	iface   string // interface ID
	name    string // interface name, for whole-document copies
	rev     string
}

type copyKey struct{ rev, pointer string }

type builder struct {
	ctx      context.Context
	opts     ResolveOptions
	f        *fetcher
	rootTyp  contract.InterfaceType
	rootDial string
	rootNode *yaml.Node
	dest     map[string]*yaml.Node // container name -> mapping node in the root
	names    map[string]map[string]bool
	copied   map[copyKey]string // -> "/components/schemas/Name" destination pointer
	origins  map[string]Origin
	problems []Problem
	cur      Ref // root ref being processed, for attributing problems
	fatal    error
	locked   bool // ResolveLocked: every root URL must be in the lock
	// Prepare mode: relative files are bundled (or recorded as owned links) and hub URLs are
	// left as written.
	files   *fileSource
	keepHub bool
	links   []OwnedLink
}

func build(ctx context.Context, doc []byte, root *yaml.Node, typ contract.InterfaceType, lock Lock, f *fetcher, opts ResolveOptions, locked bool, problems []Problem) (*Result, error) {
	b := &builder{
		ctx: ctx, opts: opts, f: f, rootTyp: typ, rootDial: dialect(typ, root), rootNode: root,
		dest: map[string]*yaml.Node{}, names: map[string]map[string]bool{},
		copied: map[copyKey]string{}, origins: map[string]Origin{}, problems: problems, locked: locked,
	}
	rctx := &docCtx{root: root, base: baseURL(root), lock: lock, typ: typ, dialect: b.rootDial}
	b.walkRoot(rctx)
	if b.fatal != nil {
		return nil, b.fatal
	}
	if len(b.problems) > 0 {
		sort.SliceStable(b.problems, func(i, j int) bool { return b.problems[i].Line < b.problems[j].Line })
		return nil, &UnresolvedError{Problems: dedupe(b.problems)}
	}
	if len(b.copied) == 0 {
		// Nothing was bundled, so the document is already self-contained: keep its bytes.
		return &Result{Lock: lock, Resolved: doc, Origins: b.origins}, nil
	}
	out, err := encode(doc, root)
	if err != nil {
		return nil, err
	}
	return &Result{Lock: lock, Resolved: out, Origins: b.origins}, nil
}

// walkRoot follows every reference of the root document that has to be copied in.
func (b *builder) walkRoot(rctx *docCtx) {
	stack := []string{}
	if b.opts.SelfInterfaceID != "" {
		stack = append(stack, b.opts.SelfInterfaceID)
	}
	scan := ScanOptions{Hosts: b.opts.Hosts}
	var walk func(n *yaml.Node, ptr string)
	walk = func(n *yaml.Node, ptr string) {
		switch n.Kind {
		case yaml.MappingNode:
			for i := 0; i+1 < len(n.Content); i += 2 {
				k, v := n.Content[i], n.Content[i+1]
				p := ptr + "/" + escape(k.Value)
				if k.Value == "$ref" && v.Kind == yaml.ScalarNode {
					ref := classify(p, v, rctx.base, scan)
					b.cur = ref
					switch {
					case ref.Kind == KindHub && !b.keepHub:
						if dest, ok := b.followHub(rctx, *ref.Hub, stack); ok {
							v.Value = "#" + dest
						}
					case ref.Kind == KindFile && b.files != nil:
						if dest, ok := b.followFile(rctx, ref, true, stack); ok && dest != "" {
							v.Value = "#" + dest
						}
					}
					continue
				}
				walk(v, p)
			}
		case yaml.SequenceNode:
			for i, c := range n.Content {
				walk(c, ptr+"/"+strconv.Itoa(i))
			}
		}
	}
	walk(rctx.root, "")
}

func dedupe(ps []Problem) []Problem {
	out := ps[:0:0]
	seen := map[Problem]bool{}
	for _, p := range ps {
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}

func (b *builder) fail(reason string) {
	r := b.cur
	b.problems = append(b.problems, Problem{Pointer: r.Pointer, Line: r.Line, Value: r.Value, Reason: reason})
}

// followHub copies what from's hub URL u names into the root and returns the destination pointer.
func (b *builder) followHub(from *docCtx, u HubURL, stack []string) (string, bool) {
	e, ok := from.lock.Find(u.URL())
	if !ok {
		// In Resolve a root URL with no entry already has its problem. Anywhere else the lock is
		// incomplete.
		if (from.id != "" || b.locked) && b.fatal == nil {
			b.fatal = fmt.Errorf("%w: no entry for %s", ErrLockMismatch, u.URL())
		}
		return "", false
	}
	t, err := b.f.get(b.ctx, e)
	if err != nil {
		if b.fatal == nil {
			b.fatal = err
		}
		return "", false
	}
	for _, id := range stack {
		if id == t.InterfaceID {
			b.fail("dependency cycle through " + u.URL())
			return "", false
		}
	}
	tdoc, err := parse(t.Spec)
	if err != nil {
		b.fail(fmt.Sprintf("%s: %v", u.URL(), err))
		return "", false
	}
	tc := &docCtx{
		root: tdoc, base: baseURL(tdoc), lock: t.Lock, typ: t.Type, dialect: dialect(t.Type, tdoc),
		id: t.RevisionID, rev: t.RevisionID, iface: t.InterfaceID, name: u.Interface,
	}
	if tc.dialect != b.rootDial {
		b.fail(fmt.Sprintf("%s uses %s but this document uses %s", u.URL(), tc.dialect, b.rootDial))
		return "", false
	}
	frag, err := url.PathUnescape(u.Fragment)
	if err != nil {
		b.fail("malformed reference fragment")
		return "", false
	}
	return b.copyFrag(tc, frag, append(stack, t.InterfaceID))
}

var badName = regexp.MustCompile(`[^A-Za-z0-9._-]`)

// copyFrag copies frag (a JSON Pointer, "" for the whole document) of tc into the root and
// returns the pointer of the copy.
func (b *builder) copyFrag(tc *docCtx, frag string, stack []string) (string, bool) {
	key := copyKey{tc.rev, frag}
	if d, ok := b.copied[key]; ok {
		return d, true
	}
	var node *yaml.Node
	name := tc.name
	if frag == "" {
		if tc.typ != contract.InterfaceTypeJSONSchema {
			b.fail("a reference to a whole OpenAPI document is not supported; name a component")
			return "", false
		}
		node = tc.root
	} else {
		if !strings.HasPrefix(frag, "/") {
			b.fail("only JSON Pointer fragments are supported, not " + frag)
			return "", false
		}
		n, ok := lookup(tc.root, frag)
		if !ok {
			b.fail("no such location in the target: " + frag)
			return "", false
		}
		node = deref(n)
		segs := strings.Split(frag[1:], "/")
		name = unescapeSeg(segs[len(segs)-1])
	}
	container := b.container(tc, frag)
	if container == "" {
		b.fail("cannot copy " + frag + " into a " + string(b.rootTyp) + " document")
		return "", false
	}
	name = b.freeName(container, badName.ReplaceAllString(name, "_"))
	destPtr := container + "/" + escape(name)
	b.copied[key] = destPtr
	b.origins[destPtr] = Origin{InterfaceID: tc.iface, RevisionID: tc.rev, Pointer: frag}

	cp := cloneNode(node)
	if frag == "" {
		stripKeys(cp, "$schema", "$id", "$defs", "definitions")
	}
	placeholder := b.place(container, name)
	b.rewrite(tc, cp, stack)
	*placeholder = *cp
	return destPtr, true
}

// rewrite follows every reference inside a copied fragment and points it at copies in the root.
func (b *builder) rewrite(tc *docCtx, n *yaml.Node, stack []string) {
	scan := ScanOptions{Hosts: b.opts.Hosts}
	switch n.Kind {
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			k, v := n.Content[i], n.Content[i+1]
			if v.Kind == yaml.ScalarNode {
				switch k.Value {
				case "$anchor", "$dynamicRef", "$dynamicAnchor", "$id":
					b.fail(k.Value + " is not supported in a referenced fragment")
					continue
				case "$ref":
					b.rewriteRef(tc, v, classify("", v, tc.base, scan), stack)
					continue
				}
			}
			if k.Value == "discriminator" && v.Kind == yaml.MappingNode {
				b.rewriteMapping(tc, v, stack)
			}
			b.rewrite(tc, v, stack)
		}
	case yaml.SequenceNode:
		for _, c := range n.Content {
			b.rewrite(tc, c, stack)
		}
	}
}

func (b *builder) rewriteRef(tc *docCtx, v *yaml.Node, ref Ref, stack []string) {
	switch ref.Kind {
	case KindLocal:
		frag, err := url.PathUnescape(strings.TrimPrefix(v.Value, "#"))
		if err != nil {
			b.fail("malformed reference fragment")
			return
		}
		if frag != "" && !strings.HasPrefix(frag, "/") {
			b.fail("only JSON Pointer fragments are supported, not #" + frag)
			return
		}
		if dest, ok := b.copyFrag(tc, frag, stack); ok {
			v.Value = "#" + dest
		}
	case KindHub:
		if b.keepHub {
			return
		}
		if dest, ok := b.followHub(tc, *ref.Hub, stack); ok {
			v.Value = "#" + dest
		}
	case KindFile:
		if b.files == nil {
			b.fail(fmt.Sprintf("%s refers to the file %s, which cannot be followed", tc.name, v.Value))
			return
		}
		ref.Value = v.Value
		if dest, ok := b.followFile(tc, ref, false, stack); ok {
			v.Value = "#" + dest
		}
	default:
		b.fail(fmt.Sprintf("%s refers to %s, which cannot be followed", tc.name, v.Value))
	}
}

// rewriteMapping repoints discriminator.mapping values that name schemas of the target.
func (b *builder) rewriteMapping(tc *docCtx, d *yaml.Node, stack []string) {
	for i := 0; i+1 < len(d.Content); i += 2 {
		if d.Content[i].Value != "mapping" || d.Content[i+1].Kind != yaml.MappingNode {
			continue
		}
		m := d.Content[i+1]
		for j := 1; j < len(m.Content); j += 2 {
			v := m.Content[j]
			if v.Kind != yaml.ScalarNode {
				continue
			}
			if strings.HasPrefix(v.Value, "#/") {
				b.rewriteRef(tc, v, Ref{Kind: KindLocal}, stack)
			} else if !strings.ContainsAny(v.Value, "/#:") && tc.typ == contract.InterfaceTypeOpenAPI {
				if _, ok := lookup(tc.root, "/components/schemas/"+escape(v.Value)); ok {
					if dest, ok := b.copyFrag(tc, "/components/schemas/"+escape(v.Value), stack); ok {
						v.Value = dest[strings.LastIndex(dest, "/")+1:]
					}
				}
			}
		}
	}
}

// container returns the pointer of the root mapping a copy of frag from tc is placed in.
func (b *builder) container(tc *docCtx, frag string) string {
	if b.rootTyp == contract.InterfaceTypeJSONSchema {
		if tc.typ == contract.InterfaceTypeOpenAPI && !strings.HasPrefix(frag, "/components/schemas/") {
			return ""
		}
		return "/$defs"
	}
	if segs := strings.Split(frag, "/"); tc.typ == contract.InterfaceTypeOpenAPI && len(segs) == 4 && segs[1] == "components" {
		return "/components/" + segs[2]
	}
	return "/components/schemas"
}

func (b *builder) freeName(container, name string) string {
	if b.names[container] == nil {
		b.names[container] = map[string]bool{}
		if m := b.mapping(container, false); m != nil {
			for i := 0; i+1 < len(m.Content); i += 2 {
				b.names[container][m.Content[i].Value] = true
			}
		}
	}
	if name == "" {
		name = "Ref"
	}
	n := name
	for i := 2; b.names[container][n]; i++ {
		n = name + strconv.Itoa(i)
	}
	b.names[container][n] = true
	return n
}

// place adds an empty entry to the container and returns its value node.
func (b *builder) place(container, name string) *yaml.Node {
	m := b.mapping(container, true)
	v := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: name}, v)
	return v
}

// mapping returns the mapping node at ptr in the root, creating it when create is set.
func (b *builder) mapping(ptr string, create bool) *yaml.Node {
	n := b.rootNode
	for _, seg := range strings.Split(ptr[1:], "/") {
		var next *yaml.Node
		for i := 0; i+1 < len(n.Content); i += 2 {
			if n.Content[i].Value == seg {
				next = deref(n.Content[i+1])
			}
		}
		if next == nil || next.Kind != yaml.MappingNode {
			if !create {
				return nil
			}
			next = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
			n.Content = append(n.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: seg}, next)
		}
		n = next
	}
	return n
}

func cloneNode(n *yaml.Node) *yaml.Node {
	c := *n
	if n.Kind == yaml.AliasNode && n.Alias != nil {
		return cloneNode(n.Alias)
	}
	c.Content = make([]*yaml.Node, len(n.Content))
	for i, ch := range n.Content {
		c.Content[i] = cloneNode(ch)
	}
	c.Anchor, c.HeadComment, c.FootComment = "", "", ""
	return &c
}

func stripKeys(n *yaml.Node, keys ...string) {
	if n.Kind != yaml.MappingNode {
		return
	}
	out := n.Content[:0]
	for i := 0; i+1 < len(n.Content); i += 2 {
		drop := false
		for _, k := range keys {
			drop = drop || n.Content[i].Value == k
		}
		if !drop {
			out = append(out, n.Content[i], n.Content[i+1])
		}
	}
	n.Content = out
}

func unescapeSeg(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "~1", "/"), "~0", "~")
}

// dialect names the schema dialect a document's schemas are written in.
func dialect(typ contract.InterfaceType, root *yaml.Node) string {
	get := func(key string) string {
		root = deref(root)
		for i := 0; root.Kind == yaml.MappingNode && i+1 < len(root.Content); i += 2 {
			if root.Content[i].Value == key {
				return root.Content[i+1].Value
			}
		}
		return ""
	}
	if typ == contract.InterfaceTypeOpenAPI {
		if v := get("openapi"); strings.HasPrefix(v, "3.1") || strings.HasPrefix(v, "3.2") {
			return "JSON Schema 2020-12"
		}
		return "OpenAPI 3.0 schemas"
	}
	for _, d := range []string{"draft-04", "draft-06", "draft-07", "2019-09"} {
		if strings.Contains(get("$schema"), d) {
			return "JSON Schema " + d
		}
	}
	return "JSON Schema 2020-12"
}

// encode writes root in the format of orig.
func encode(orig []byte, root *yaml.Node) ([]byte, error) {
	if json.Valid(orig) {
		var buf bytes.Buffer
		if err := writeJSON(&buf, root); err != nil {
			return nil, err
		}
		var out bytes.Buffer
		if err := json.Indent(&out, buf.Bytes(), "", "  "); err != nil {
			return nil, err
		}
		out.WriteByte('\n')
		return out.Bytes(), nil
	}
	clearFlow(root)
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(root); err != nil {
		return nil, err
	}
	return buf.Bytes(), enc.Close()
}

func clearFlow(n *yaml.Node) {
	if n.Kind == yaml.MappingNode || n.Kind == yaml.SequenceNode {
		n.Style = 0
	}
	for _, c := range n.Content {
		clearFlow(c)
	}
}

// writeJSON writes a node tree as JSON, keeping key order.
func writeJSON(buf *bytes.Buffer, n *yaml.Node) error {
	n = deref(n)
	switch n.Kind {
	case yaml.MappingNode:
		buf.WriteByte('{')
		for i := 0; i+1 < len(n.Content); i += 2 {
			if i > 0 {
				buf.WriteByte(',')
			}
			k, _ := json.Marshal(n.Content[i].Value)
			buf.Write(k)
			buf.WriteByte(':')
			if err := writeJSON(buf, n.Content[i+1]); err != nil {
				return err
			}
		}
		buf.WriteByte('}')
	case yaml.SequenceNode:
		buf.WriteByte('[')
		for i, c := range n.Content {
			if i > 0 {
				buf.WriteByte(',')
			}
			if err := writeJSON(buf, c); err != nil {
				return err
			}
		}
		buf.WriteByte(']')
	default:
		var v any
		if err := n.Decode(&v); err != nil {
			return err
		}
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		buf.Write(b)
	}
	return nil
}
