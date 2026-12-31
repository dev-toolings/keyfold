package mobile

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"strings"
	"time"

	"keyfold/internal/vault"
)

func canonicalService(service string) string {
	if appID.MatchString(service) {
		return service
	}
	u, err := url.Parse(service)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Hostname() == "" || strings.ContainsAny(u.Host, "\\%") {
		return ""
	}
	return "https://" + strings.ToLower(u.Host)
}

// SaveTarget returns "new" or a single account ID. Never silently choose
// between multiple logins, bypass item restrictions or create from a partial list.
func (v *Vault) SaveTarget(service, username string) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return targetFor(v.current, service, username)
}
func targetFor(s *state, service, username string) (string, error) {
	if s == nil || s.token == "" || s.synced == 0 {
		return "", errOffline
	}
	origin := canonicalService(service)
	if origin == "" || strings.TrimSpace(username) == "" || len(s.items) != len(s.records) {
		return "", errRecord
	}
	target := "new"
	for id, it := range s.items {
		if it.Kind != "login" || it.Username != username {
			continue
		}
		for _, u := range it.URLs {
			if canonicalService(u) != origin {
				continue
			}
			if target != "new" || !serviceMatch(service, it, false) {
				return "", errConflict
			}
			target = id
			break
		}
	}
	return target, nil
}

// SaveLogin is an online operation after explicit confirmation of SaveTarget.
// A deterministic, vault-private creation ID prevents duplicate concurrent
// provider creations. Existing records always use a revision precondition.
func (v *Vault) SaveLogin(service, username, value, target string) error {
	v.network.Lock()
	defer v.network.Unlock()
	v.mu.Lock()
	s := v.current
	expected, err := targetFor(s, service, username)
	v.mu.Unlock()
	if err != nil {
		return err
	}
	if target != expected || value == "" {
		return errConflict
	}
	if target != "new" {
		return v.updateValue(target, value, "")
	}
	origin := canonicalService(service)
	now := time.Now().UTC().Format(time.RFC3339)
	it := vault.Item{V: vault.ItemVersion, Kind: "login", Name: strings.TrimPrefix(origin, "https://") + " (" + username + ")", Username: username, Value: value, URLs: []string{origin}, CreatedAt: now, UpdatedAt: now}
	mac := hmac.New(sha256.New, []byte(s.id.String()))
	mac.Write([]byte("keyfold-provider-create-v1\x00" + origin + "\x00" + username))
	key := hex.EncodeToString(mac.Sum(nil)[:16])
	ct, err := vault.EncryptItem(it, s.id.Recipient())
	if err != nil {
		return errRecord
	}
	v.mu.Lock()
	valid := s == v.current
	v.mu.Unlock()
	if !valid {
		return errLocked
	}
	if err := v.request("PUT", "items/"+key, s.token, "", map[string]any{"ciphertext": ct}, nil, "*"); err != nil {
		v.observe(s, err)
		return err
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if s == v.current {
		sum := sha256.Sum256(ct)
		s.records = append(s.records, record{ID: key, ETag: hex.EncodeToString(sum[:]), Ciphertext: ct})
		s.items[key] = it
	}
	return nil
}
