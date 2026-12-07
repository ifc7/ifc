package refs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"sort"

	"github.com/ifc7/ifc/pkg/plugins/contract"
)

var (
	// ErrNotFound is returned by a Resolver when the interface, release or revision does not exist.
	ErrNotFound = errors.New("not found")
	// ErrForbidden is returned by a Resolver when the caller may not read the target.
	ErrForbidden = errors.New("not permitted")
	// ErrLockMismatch is returned (wrapped) when a stored lock no longer matches what it names:
	// an entry is missing, or the target revision's checksum has changed.
	ErrLockMismatch = errors.New("lock does not match")
)

// Target is a resolved hub document.
type Target struct {
	InterfaceID string
	RevisionID  string
	Release     string // semver, empty when the URL resolved to an unreleased revision
	Type        contract.InterfaceType
	Spec        []byte
	// Lock is the target revision's own lock. Its entries resolve the hub references inside Spec.
	Lock Lock
}

// RevisionResolver looks up one revision by ID. Revisions are immutable, so callers may cache.
type RevisionResolver interface {
	ResolveRevision(ctx context.Context, revisionID string) (Target, error)
}

// Resolver maps hub URLs to targets. It must answer from the hub's own storage: Resolve never
// fetches anything itself. It returns ErrNotFound or ErrForbidden (possibly wrapped) for a URL
// that cannot be used; any other error aborts resolution.
type Resolver interface {
	RevisionResolver
	// Resolve returns the target for u. An unversioned URL resolves to the latest release, else
	// the latest revision; a versioned URL to that release. The fragment is ignored.
	Resolve(ctx context.Context, u HubURL) (Target, error)
}

// LockEntry records what one distinct hub URL resolved to.
type LockEntry struct {
	URL         string `json:"url"` // as written, without fragment
	InterfaceID string `json:"interfaceId"`
	RevisionID  string `json:"revisionId"`
	Release     string `json:"release"`  // empty when unreleased
	Floating    bool   `json:"floating"` // true for unversioned URLs
	SHA256      string `json:"sha256"`   // hex checksum of the target revision's spec
}

// Lock is the set of entries for one revision, ordered by URL.
type Lock struct {
	Entries []LockEntry `json:"entries"`
}

// Find returns the entry for a URL (without fragment).
func (l Lock) Find(url string) (LockEntry, bool) {
	for _, e := range l.Entries {
		if e.URL == url {
			return e, true
		}
	}
	return LockEntry{}, false
}

func (l *Lock) add(e LockEntry) {
	l.Entries = append(l.Entries, e)
	sort.Slice(l.Entries, func(i, j int) bool { return l.Entries[i].URL < l.Entries[j].URL })
}

func checksum(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Origin says where a definition in the resolved copy came from.
type Origin struct {
	InterfaceID string `json:"interfaceId"`
	RevisionID  string `json:"revisionId"`
	Pointer     string `json:"pointer"` // location in the target document
}

// Result is the outcome of Resolve and ResolveLocked.
type Result struct {
	Lock Lock
	// Resolved is the self-contained document: every hub reference replaced by a copy inside
	// the document. It has the same format (JSON or YAML) as the input.
	Resolved []byte
	// Origins maps the pointer of each copied definition in Resolved (for example
	// /components/schemas/Address) to its source. Anything beneath such a pointer originates
	// there too.
	Origins map[string]Origin
}

// ResolveOptions configures Resolve and ResolveLocked.
type ResolveOptions struct {
	// Hosts are the hub hosts hub URLs may name.
	Hosts []string
	// SelfInterfaceID is the interface the document belongs to. It lets Resolve reject a
	// dependency cycle that leads back to the document itself. Optional.
	SelfInterfaceID string
}

// Checksum returns the value recorded in LockEntry.SHA256 for a spec.
func Checksum(spec []byte) string { return checksum(spec) }
