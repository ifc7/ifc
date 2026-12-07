package refs

import (
	"net/url"
	"strings"

	"golang.org/x/mod/semver"
)

// HubURL is a parsed hub reference:
// https://{host}/i/{owner}/{interface}[/vX.Y.Z]#{json-pointer}.
type HubURL struct {
	Host      string // as written, lower-cased
	Owner     string // may carry a leading @ for personal owners
	Interface string
	Version   string // "vX.Y.Z", empty when unversioned ("latest")
	Fragment  string // JSON Pointer without the leading #, empty for the whole document
}

// Floating reports whether the URL is unversioned and so moves when its target releases.
func (u HubURL) Floating() bool { return u.Version == "" }

// URL returns the URL without its fragment. It is the key of a lock entry.
func (u HubURL) URL() string {
	s := "https://" + u.Host + "/i/" + u.Owner + "/" + u.Interface
	if u.Version != "" {
		s += "/" + u.Version
	}
	return s
}

// String returns the URL including its fragment.
func (u HubURL) String() string {
	if u.Fragment == "" {
		return u.URL()
	}
	return u.URL() + "#" + u.Fragment
}

// ParseHubURL parses s as a hub URL for one of hosts. It reports false for anything else,
// including a hub URL for a host that is not in hosts (such a URL is an external URL).
// Hosts are compared case-insensitively. The scheme must be https, except for localhost hosts
// which may use http.
func ParseHubURL(s string, hosts []string) (HubURL, bool) {
	u, err := url.Parse(s)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery {
		return HubURL{}, false
	}
	host := strings.ToLower(u.Host)
	if !hostAllowed(host, hosts) {
		return HubURL{}, false
	}
	switch u.Scheme {
	case "https":
	case "http":
		if !isLocalHost(host) {
			return HubURL{}, false
		}
	default:
		return HubURL{}, false
	}
	parts := strings.Split(strings.TrimPrefix(u.EscapedPath(), "/"), "/")
	if len(parts) < 3 || len(parts) > 4 || parts[0] != "i" || u.EscapedPath()[0] != '/' {
		return HubURL{}, false
	}
	h := HubURL{Host: host, Owner: parts[1], Interface: parts[2]}
	if h.Owner == "" || h.Owner == "@" || h.Interface == "" {
		return HubURL{}, false
	}
	if len(parts) == 4 {
		v := parts[3]
		if !strings.HasPrefix(v, "v") || !semver.IsValid(v) || semver.Canonical(v) != v || strings.Contains(v, "+") {
			return HubURL{}, false
		}
		h.Version = v
	}
	if u.Fragment != "" {
		if !strings.HasPrefix(u.Fragment, "/") {
			return HubURL{}, false
		}
		h.Fragment = u.Fragment
	}
	return h, true
}

func hostAllowed(host string, hosts []string) bool {
	for _, h := range hosts {
		if strings.EqualFold(h, host) {
			return true
		}
	}
	return false
}

func isLocalHost(host string) bool {
	name := host
	if i := strings.LastIndex(name, ":"); i >= 0 && !strings.HasSuffix(name, "]") {
		name = name[:i]
	}
	return name == "localhost" || name == "127.0.0.1" || name == "[::1]"
}
