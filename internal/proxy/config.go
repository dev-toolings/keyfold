// Package proxy is the loopback reverse proxy behind kf proxy. A client sends
// a throwaway token in the header an API reads its credential from, and the
// proxy puts the vault value in its place on the way to an upstream the user
// declared in proxy.json. The client never holds the vault value.
package proxy

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"keyfold/internal/hosts"
)

// Entry is one upstream declared in proxy.json.
type Entry struct {
	Alias    string
	Upstream *url.URL // scheme, host and base path, nothing else
	Header   string   // canonical name of the header that carries the credential
	Ref      string   // the kf:// reference of the declared value

	prefix, suffix string // the declared value around its placeholder
}

// Value returns the declared header value with v in place of the placeholder.
func (e Entry) Value(v string) string { return e.prefix + v + e.suffix }

// Path is where the user declares the upstreams kf proxy may reach: next to
// sources.json.
func Path() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "keyfold", "proxy.json"), nil
}

type rawEntry struct {
	Upstream string `json:"upstream"`
	Header   string `json:"header"`
	Value    string `json:"value"`
}

// Load returns the entries of the file at name, sorted by alias. A file
// others can write is refused, as sources.json is: whoever writes it chooses
// where a vault value is sent. Every invalid entry is named by its alias; the
// errors never repeat an upstream or a value, which may hold a secret typed
// there by mistake.
func Load(name string) ([]Entry, error) {
	f, err := os.Open(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf(`no proxy file: the user declares upstreams in %s, as {"<alias>": {"upstream": "https://api.example.com", "header": "Authorization", "value": "Bearer {{ kf://name/field }}"}}`, name)
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat() // of the file that is read, not of whatever the path names next
	if err != nil {
		return nil, err
	}
	if fi.Mode().Perm()&0o022 != 0 {
		return nil, fmt.Errorf("%s is writable by group or others (mode %o): chmod 600 it", name, fi.Mode().Perm())
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}
	var raw map[string]rawEntry
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("%s declares no upstream", name)
	}
	aliases := make([]string, 0, len(raw))
	for alias := range raw {
		aliases = append(aliases, alias)
	}
	slices.Sort(aliases)
	var entries []Entry
	var invalid []error
	for _, alias := range aliases {
		e, err := parseEntry(alias, raw[alias])
		if err != nil {
			invalid = append(invalid, fmt.Errorf("%s: entry %q: %w", name, alias, err))
			continue
		}
		entries = append(entries, e)
	}
	if len(invalid) > 0 {
		return nil, errors.Join(invalid...)
	}
	return entries, nil
}

var aliasSyntax = regexp.MustCompile(`^[a-z0-9-]{1,32}$`)

// placeholder is the one of kf inject: {{ kf://name/field }}.
var placeholder = regexp.MustCompile(`\{\{\s*(kf://[^}]+?)\s*\}\}`)

func parseEntry(alias string, r rawEntry) (Entry, error) {
	if !aliasSyntax.MatchString(alias) {
		return Entry{}, errors.New("an alias takes lower case letters, digits and -, 1 to 32 characters")
	}
	if alias == "token" {
		return Entry{}, errors.New("this alias would be announced as KF_PROXY_TOKEN, the name of the throwaway token")
	}
	u, err := parseUpstream(r.Upstream)
	if err != nil {
		return Entry{}, err
	}
	header := http.CanonicalHeaderKey(r.Header)
	if !isToken(r.Header) {
		return Entry{}, errors.New("header must be one HTTP header name")
	}
	switch header {
	case "Host", "Content-Length", "Connection", "Proxy-Connection", "Keep-Alive", "Proxy-Authenticate",
		"Proxy-Authorization", "Te", "Trailer", "Transfer-Encoding", "Upgrade":
		return Entry{}, fmt.Errorf("header %s describes the connection and cannot carry a credential", header)
	}
	m := placeholder.FindAllStringSubmatchIndex(r.Value, -1)
	if len(m) != 1 {
		return Entry{}, errors.New("value must hold exactly one {{ kf://name/field }}")
	}
	e := Entry{Alias: alias, Upstream: u, Header: header, Ref: r.Value[m[0][2]:m[0][3]],
		prefix: r.Value[:m[0][0]], suffix: r.Value[m[0][1]:]}
	// A server trims the value it receives: one that starts or ends with a
	// space could never be matched by a client.
	if !validHeaderValue(e.prefix) || !validHeaderValue(e.suffix) || strings.TrimLeft(e.prefix, " \t") != e.prefix || strings.TrimRight(e.suffix, " \t") != e.suffix {
		return Entry{}, errors.New("value must be text a header can carry: no control character, no space at either end")
	}
	return e, nil
}

// parseUpstream accepts https://host[:port][/base], or http:// on a loopback
// host. The credential travels in a header: never in clear over a network.
func parseUpstream(s string) (*url.URL, error) {
	u, err := url.Parse(s)
	if err != nil || u.Opaque != "" || u.Hostname() == "" {
		return nil, errors.New("upstream must be https://host[:port][/base]")
	}
	if u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil, errors.New("upstream must not hold user info, a query or a fragment")
	}
	if u.Scheme != "https" && (u.Scheme != "http" || !hosts.Loopback(hosts.Name(u.Host))) {
		return nil, errors.New("upstream must be an https:// URL, plain http is only accepted for a loopback address")
	}
	base := strings.TrimRight(u.Path, "/")
	if u.RawPath != "" || (base != "" && path.Clean(base) != base) {
		return nil, errors.New("upstream base path must be plain: no escaped character, no empty, . or .. segment")
	}
	return &url.URL{Scheme: u.Scheme, Host: u.Host, Path: base}, nil
}

// isToken reports whether s is a header name (RFC 9110, token).
func isToken(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !('a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || strings.IndexByte("!#$%&'*+-.^_`|~", c) >= 0) {
			return false
		}
	}
	return true
}

// validHeaderValue reports whether s holds no control character but the tab.
func validHeaderValue(s string) bool {
	for i := 0; i < len(s); i++ {
		if c := s[i]; (c < 0x20 && c != '\t') || c == 0x7f {
			return false
		}
	}
	return true
}
