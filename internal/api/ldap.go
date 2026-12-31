package api

import (
	"crypto/tls"
	"encoding/json"
	"errors"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"time"

	"github.com/go-ldap/ldap/v3"

	"keyfold/internal/store"
)

type ldapOptions struct {
	URL      string            `json:"url"`
	Base     string            `json:"base"`
	Filter   string            `json:"filter"`
	BindDN   string            `json:"bindDN"`
	Password string            `json:"password"`
	Groups   map[string]string `json:"groups"`
}
type directoryDiff struct {
	Add     []string `json:"add"`
	Update  []string `json:"update"`
	Remove  []string `json:"remove"`
	Groups  []string `json:"groups"`
	Preview string   `json:"preview"`
}

func (d directoryDiff) changed() bool {
	return len(d.Add)+len(d.Update)+len(d.Remove)+len(d.Groups) > 0
}

var errDirectory = errors.New("directory configuration or results unavailable")

func (c *ldapOptions) read(path string) (*ldap.SearchResult, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 65536 {
		return nil, errDirectory
	}
	raw, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(raw, c) != nil || c.Base == "" || c.Filter == "" || c.BindDN == "" || c.Password == "" {
		return nil, errDirectory
	}
	u, err := url.Parse(c.URL)
	if err != nil || u.Scheme != "ldaps" || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return nil, errDirectory
	}
	conn, err := ldap.DialURL(c.URL, ldap.DialWithDialer(&net.Dialer{Timeout: 5 * time.Second}), ldap.DialWithTLSConfig(&tls.Config{ServerName: u.Hostname(), MinVersion: tls.VersionTLS12}))
	if err != nil {
		return nil, errDirectory
	}
	defer conn.Close()
	conn.SetTimeout(10 * time.Second)
	if err = conn.Bind(c.BindDN, c.Password); err != nil {
		return nil, errDirectory
	}
	return conn.Search(ldap.NewSearchRequest(c.Base, ldap.ScopeWholeSubtree, ldap.NeverDerefAliases, 1000, 10, false, c.Filter, []string{"entryUUID", "uid", "memberOf", "keyfoldAccount", "accountStatus"}, nil))
}

// Reconcile mutates a detached snapshot only. Never apply partial results,
// ambiguous IDs, unmanaged groups or a different identity for a known account.
func (c ldapOptions) reconcile(f *household, result *ldap.SearchResult, accounts map[string]string, now time.Time) (directoryDiff, error) {
	diff := directoryDiff{}
	if result == nil || len(result.Referrals) > 0 || len(result.Entries) >= 1000 {
		return diff, errDirectory
	}
	users := map[string]directoryUser{}
	groups := map[string]map[string]bool{}
	for _, id := range c.Groups {
		if !store.ValidID(id) || groups[id] != nil || f.Directory.Groups[id] != "" {
			return diff, errDirectory
		}
		groups[id] = map[string]bool{}
	}
	for _, entry := range result.Entries {
		get := func(key string) string {
			values := entry.GetEqualFoldAttributeValues(key)
			if len(values) != 1 {
				return ""
			}
			return values[0]
		}
		id, status := get("keyfoldAccount"), get("accountStatus")
		if accounts[id] == "" || users[id].ID != "" || (status != "active" && status != "disabled") {
			return diff, errDirectory
		}
		users[id] = directoryUser{id, get("entryUUID"), get("uid"), status == "active", "ldap"}
		if status == "active" && f.Members[id] != "" {
			for _, dn := range entry.GetEqualFoldAttributeValues("memberOf") {
				if group := c.Groups[dn]; group != "" {
					groups[group][id] = true
				}
			}
		}
	}
	for id, prior := range f.Directory.Users {
		if prior.Source == "ldap" && prior.Active && users[id].ID == "" {
			if accounts[id] == "" {
				return diff, errDirectory
			}
			prior.Active = false
			users[id] = prior
		}
	}
	for _, id := range slices.Sorted(maps.Keys(users)) {
		prior, current := f.Directory.Users[id], users[id]
		if prior == current {
			continue
		}
		if !f.provision(current, now) {
			return diff, errDirectory
		}
		switch {
		case !current.Active:
			diff.Remove = append(diff.Remove, id)
		case !prior.Active:
			diff.Add = append(diff.Add, id)
		default:
			diff.Update = append(diff.Update, id)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(groups)) {
		if !maps.Equal(f.Groups[id], groups[id]) {
			f.Groups[id] = groups[id]
			diff.Groups = append(diff.Groups, id)
		}
	}
	if !f.reconcileEnvelopes() {
		return diff, errDirectory
	}
	snapshot, _ := json.Marshal([]any{f.Revision, users, groups})
	diff.Preview = tokenHash(string(snapshot))
	return diff, nil
}

func (s *server) ldapSync(w http.ResponseWriter, r *http.Request) {
	var cmd struct {
		Preview         string `json:"preview"`
		ConfirmRemovals int    `json:"confirmRemovals"`
	}
	if !decode(w, r, &cmd) {
		return
	}
	state, raw, err := s.family.loadDirectory()
	if err != nil {
		internalError(w, err)
		return
	}
	_, recipient, err := s.store.Identity()
	if err != nil || state.Members[tokenHash(recipient)] != "owner" {
		fail(w, 403, "owner required")
		return
	}
	var cfg ldapOptions
	result, err := cfg.read(os.Getenv("KEYFOLD_LDAP_FILE"))
	if err != nil {
		fail(w, 503, "directory unavailable")
		return
	}
	diff, err := cfg.reconcile(state, result, s.family.accounts, s.now())
	if err != nil {
		fail(w, 409, "incomplete or conflicting directory")
		return
	}
	if cmd.Preview != "" {
		if cmd.Preview != diff.Preview || cmd.ConfirmRemovals != len(diff.Remove) {
			fail(w, 409, "refresh and confirm the current directory changes")
			return
		}
		if diff.changed() {
			if err = s.family.saveDirectory(state, raw, "ldap-sync", "", s.now()); err != nil {
				fail(w, directoryConflict(err), "could not reconcile directory")
				return
			}
			for _, id := range diff.Remove {
				if err = s.family.stores[id].EndSessions(); err != nil {
					internalError(w, err)
					return
				}
			}
		}
	}
	writeJSON(w, 200, diff)
}
