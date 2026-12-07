package project

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ifc7/ifc/internal"
	"github.com/ifc7/ifc/internal/client"
	"github.com/ifc7/ifc/pkg/plugins/contract"
	"github.com/ifc7/ifc/pkg/refs"
)

// PrepareError reports the references of one file that cannot be used, one per line as
// file:line  $ref  reason.
type PrepareError struct {
	Path     string
	Problems []refs.Problem
}

func (e *PrepareError) Error() string {
	var b strings.Builder
	for i, p := range e.Problems {
		if i > 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "%s:%d  %s  %s", e.Path, p.Line, p.Value, p.Reason)
	}
	return b.String()
}

// Is makes errors.Is(err, refs.ErrUnresolved) true.
func (e *PrepareError) Is(target error) bool { return target == refs.ErrUnresolved }

// refHosts are the hub hosts a hub URL in a document may name: the known hubs and the hub this
// CLI talks to.
func refHosts() []string {
	hosts := slices.Clone(knownAPIHosts)
	if hub, err := internal.HubURL(); err == nil && !slices.Contains(hosts, hub.Host) {
		hosts = append(hosts, hub.Host)
	}
	return hosts
}

// relativeTo returns file as a slash-separated path inside dir, when it is inside it.
func relativeTo(dir, file string) (string, bool) {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return "", false
	}
	absFile, err := filepath.Abs(file)
	if err != nil {
		return "", false
	}
	rel, err := filepath.Rel(absDir, absFile)
	if err != nil {
		return "", false
	}
	rel = filepath.ToSlash(rel)
	return rel, fs.ValidPath(rel)
}

// specRoot returns the directory that files a document refers to are read from, and the
// document's path inside it. That is the project root (the working directory) for a file inside
// it; for any other file it is the file's own directory, so nothing beside the project is
// reachable by accident.
func specRoot(specPath string) (root, rel string) {
	if rel, ok := relativeTo(".", specPath); ok {
		return ".", rel
	}
	abs, err := filepath.Abs(specPath)
	if err != nil {
		return ".", filepath.ToSlash(specPath)
	}
	return filepath.Dir(abs), filepath.Base(abs)
}

// ownedPaths maps the path of each owned interface that is inside root to its name.
func (p *Project) ownedPaths(root string) map[string]string {
	owned := make(map[string]string, len(p.config.Own))
	for _, o := range p.config.Own {
		if rel, ok := relativeTo(root, o.Path); ok {
			owned[rel] = o.Name
		}
	}
	return owned
}

// guessType tells OpenAPI from JSON Schema without validating, so a document with references
// that are not resolved yet can still be prepared.
func guessType(raw []byte) contract.InterfaceType {
	var doc map[string]any
	if err := yamlUnmarshal(raw, &doc); err == nil {
		for _, k := range []string{"openapi", "swagger"} {
			if _, ok := doc[k]; ok {
				return contract.InterfaceTypeOpenAPI
			}
		}
	}
	return contract.InterfaceTypeJSONSchema
}

// prepareOwned bundles the files an owned document refers to and records its links to other
// owned interfaces. Problems are returned as a *PrepareError.
func (p *Project) prepareOwned(own Owned, raw []byte) (refs.Prepared, error) {
	root, specPath := specRoot(own.Path)
	prep, err := refs.Prepare(raw, guessType(raw), refs.PrepareOptions{
		Root: os.DirFS(root), SpecPath: specPath, Owned: p.ownedPaths(root), Hosts: refHosts(),
	})
	var ue *refs.UnresolvedError
	if errors.As(err, &ue) {
		return refs.Prepared{}, &PrepareError{Path: own.Path, Problems: ue.Problems}
	}
	return prep, err
}

// linkURLs returns the hub URL of each owned interface the links name. Interfaces that have no
// hub URL yet are returned by name in missing. The scheme and host are those of the hub this
// CLI pushes to, so a link always names the hub it was pushed to; the interface's own path is
// the canonical path the hub gave it.
func (p *Project) linkURLs(links []refs.OwnedLink) (urls map[string]string, missing []string) {
	hub, err := internal.HubURL()
	urls = map[string]string{}
	for _, l := range links {
		if _, done := urls[l.Interface]; done || slices.Contains(missing, l.Interface) {
			continue
		}
		canonical, ok := p.canonicalPathOf(l.Interface)
		if !ok || err != nil {
			missing = append(missing, l.Interface)
			continue
		}
		u := url.URL{Scheme: hub.Scheme, Host: hub.Host, Path: canonical}
		urls[l.Interface] = u.String()
	}
	return urls, missing
}

// canonicalPathOf returns "/i/owner/name" for an owned interface that exists on the hub.
func (p *Project) canonicalPathOf(name string) (string, bool) {
	for _, o := range p.config.Own {
		if o.Name != name || o.Ref == "" {
			continue
		}
		if path, ok := canonicalURLPath(o.Ref); ok {
			return path, true
		}
		if key, ok := p.localManifestKeyForOwned(o); ok {
			if _, ifc, ok := p.manifest.findInterface(key); ok && ifc.CanonicalUrl != "" {
				return canonicalURLPath(ifc.CanonicalUrl)
			}
		}
	}
	return "", false
}

// preparedSpec is what a committed owned document looks like right now.
type preparedSpec struct {
	// Doc is the document as it would be stored: with owned links filled in when every linked
	// interface has a hub URL, otherwise with them as written.
	Doc []byte
	// Unfilled is the document with owned links as written. It equals Doc when nothing links.
	Unfilled []byte
	Links    []refs.OwnedLink
	// Filled reports whether Doc has its links filled in (or has none).
	Filled bool
}

func (p *Project) prepareSpec(own Owned, raw []byte) (preparedSpec, error) {
	prep, err := p.prepareOwned(own, raw)
	if err != nil {
		return preparedSpec{}, err
	}
	out := preparedSpec{Doc: prep.Doc, Unfilled: prep.Doc, Links: prep.Links, Filled: true}
	if len(prep.Links) == 0 {
		return out, nil
	}
	urls, missing := p.linkURLs(prep.Links)
	if len(missing) > 0 {
		out.Filled = false
		return out, nil
	}
	if out.Doc, err = refs.Link(prep, urls); err != nil {
		return preparedSpec{}, err
	}
	return out, nil
}

// matches reports whether the checksum is that of this document, either filled in or, for a
// revision still waiting for its links, as written.
func (s preparedSpec) matches(checksum string, pending bool) bool {
	if sha256Checksum(s.Doc) == checksum {
		return true
	}
	return pending && sha256Checksum(s.Unfilled) == checksum
}

// fillLinks turns the owned links of an interface's latest revision into hub URLs once every
// linked interface has one. The revision is re-keyed to its new checksum.
func (p *Project) fillLinks(ifc *ManifestInterface, name string) error {
	if !ifc.LinksPending || ifc.LatestRevision == nil {
		return nil
	}
	urls, missing := p.linkURLs(ifc.Links)
	if len(missing) > 0 {
		return fmt.Errorf("interface %q links to %s, which is not on the hub yet; push %s first",
			name, strings.Join(missing, ", "), strings.Join(missing, ", "))
	}
	latest := ifc.LatestRevision
	// A revision that was never pushed is keyed by its checksum.
	oldKey, rev := "", (*client.InterfaceRevision)(nil)
	for k, r := range ifc.Revisions {
		if r != nil && r.Checksum == latest.Checksum {
			oldKey, rev = k, r
			break
		}
	}
	if rev == nil {
		return fmt.Errorf("the latest revision of %q is not in the local manifest", name)
	}
	doc, err := base64Decode(rev.Specification)
	if err != nil {
		return fmt.Errorf("error decoding the committed specification of %q: %w", name, err)
	}
	filled, err := refs.Link(refs.Prepared{Doc: doc, Links: ifc.Links}, urls)
	if err != nil {
		return fmt.Errorf("error linking %q: %w", name, err)
	}
	sha, enc := sha256Checksum(filled), base64Encode(filled)
	rev.Checksum, rev.Specification = sha, enc
	latest.Checksum, latest.Specification = sha, enc
	ifc.rekeyRevision(oldKey, sha)
	ifc.LinksPending = false
	return nil
}

// orderByLinks puts every owned interface after the ones it links to, keeping ifc.yaml order
// otherwise. A cycle is an error naming the interfaces involved.
func (p *Project) orderByLinks(targets []Owned) ([]Owned, error) {
	deps := map[string][]string{}
	inSet := map[string]bool{}
	for _, o := range targets {
		inSet[o.Name] = true
	}
	for _, o := range targets {
		key, ok := p.localManifestKeyForOwned(o)
		if !ok {
			continue
		}
		if _, ifc, ok := p.manifest.findInterface(key); ok {
			for _, l := range ifc.Links {
				if inSet[l.Interface] && l.Interface != o.Name && !slices.Contains(deps[o.Name], l.Interface) {
					deps[o.Name] = append(deps[o.Name], l.Interface)
				}
				if l.Interface == o.Name {
					return nil, fmt.Errorf("interface %q links to itself", o.Name)
				}
			}
		}
	}
	var out []Owned
	state := map[string]int{} // 1 visiting, 2 done
	var stack []string
	var visit func(o Owned) error
	byName := map[string]Owned{}
	for _, o := range targets {
		byName[o.Name] = o
	}
	visit = func(o Owned) error {
		switch state[o.Name] {
		case 2:
			return nil
		case 1:
			i := slices.Index(stack, o.Name)
			return fmt.Errorf("owned interfaces link to each other: %s", strings.Join(append(slices.Clone(stack[i:]), o.Name), " -> "))
		}
		state[o.Name] = 1
		stack = append(stack, o.Name)
		for _, d := range deps[o.Name] {
			if err := visit(byName[d]); err != nil {
				return err
			}
		}
		stack = stack[:len(stack)-1]
		state[o.Name] = 2
		out = append(out, o)
		return nil
	}
	for _, o := range targets {
		if err := visit(o); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// workingCopy returns the bytes of an owned file's working copy as they would be committed:
// files bundled in, and owned links filled in or, for a revision still waiting for its links,
// as written. It is what status, diff and checkout compare with the manifest.
func (p *Project) workingCopy(own Owned, raw []byte) ([]byte, error) {
	prepared, err := p.prepareSpec(own, raw)
	if err != nil {
		return nil, err
	}
	if key, ok := p.localManifestKeyForOwned(own); ok {
		if _, ifc, ok := p.manifest.findInterface(key); ok && ifc.LinksPending {
			return prepared.Unfilled, nil
		}
	}
	return prepared.Doc, nil
}
