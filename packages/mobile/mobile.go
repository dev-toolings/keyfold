// Package mobile exposes a small, bindable API for native Keyfold clients.
// No filesystem access, global session, CLI socket or platform credentials.
package mobile

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"keyfold/internal/vault"
)

type record struct {
	ID         string `json:"id"`
	ETag       string `json:"etag"`
	Ciphertext []byte `json:"ciphertext"`
}
type snapshot struct {
	Server   string
	Identity []byte
	Master   []byte `json:",omitempty"`
	Records  []record
	Synced   int64
}
type envelope struct {
	Data json.RawMessage
	MAC  []byte
}
type state struct {
	id      vault.Identity
	wrapped []byte
	token   string
	records []record
	items   map[string]vault.Item
	synced  int64
}

// Vault belongs to one HTTPS origin. Lock invalidates outstanding asynchronous
// refreshes immediately, even when the network is stalled.
type Vault struct {
	mu         sync.Mutex
	network    sync.Mutex
	origin     string
	http       *http.Client
	current    *state
	rejected   bool
	generation uint64
}

func NewVault(server string) (*Vault, error) {
	u, err := url.Parse(server)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Path != "" && u.Path != "/" {
		return nil, errors.New("an HTTPS server origin is required")
	}
	return &Vault{origin: "https://" + u.Host, http: &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

var (
	errLocked   = errors.New("vault locked")
	errSnapshot = errors.New("invalid or incompatible offline copy")
	errPassword = errors.New("incorrect password or unreadable identity")
	errRecord   = errors.New("record unavailable")
)

func decode(id vault.Identity, records []record) (map[string]vault.Item, error) {
	if records == nil {
		return nil, errSnapshot
	}
	seen := map[string]bool{}
	items := map[string]vault.Item{}
	for _, r := range records {
		key, err := hex.DecodeString(r.ID)
		if err != nil || len(key) != 16 || seen[r.ID] {
			return nil, errSnapshot
		}
		seen[r.ID] = true
		sum := sha256.Sum256(r.Ciphertext)
		if hex.EncodeToString(sum[:]) != r.ETag {
			continue
		}
		it, err := vault.DecryptItem(r.Ciphertext, id)
		if err != nil {
			continue
		}
		it, _ = vault.Upgrade(it)
		if vault.Check(it) == nil {
			items[r.ID] = it
		}
	}
	return items, nil
}

func snapshotMAC(id vault.Identity, data []byte) []byte {
	mac := hmac.New(sha256.New, []byte(id.String()))
	mac.Write([]byte("keyfold-mobile-cache-v1"))
	mac.Write(data)
	return mac.Sum(nil)
}

// Unlock never makes a network request. The master password decrypts the
// wrapped identity locally. A rejected session must sign in online again.
func (v *Vault) Unlock(cache []byte, password string) error {
	v.mu.Lock()
	gen, rejected := v.generation, v.rejected
	v.mu.Unlock()
	if rejected {
		return errRejected
	}
	var env envelope
	var s snapshot
	if len(cache) > maxCache || json.Unmarshal(cache, &env) != nil || json.Unmarshal(env.Data, &s) != nil || s.Server != v.origin || s.Synced <= 0 {
		return errSnapshot
	}
	id, err := vault.UnwrapIdentity(s.Identity, password)
	if err != nil {
		return errPassword
	}
	if !hmac.Equal(env.MAC, snapshotMAC(id, env.Data)) {
		return errSnapshot
	}
	items, err := decode(id, s.Records)
	if err != nil {
		return err
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if gen != v.generation || v.current != nil {
		return errLocked
	}
	if len(s.Master) > 0 {
		s.Identity = s.Master
	}
	v.current = &state{id: id, wrapped: s.Identity, items: items, records: s.Records, synced: s.Synced}
	v.generation++
	return nil
}

func (v *Vault) Lock() {
	v.mu.Lock()
	previous := v.current
	v.current = nil
	v.generation++
	v.mu.Unlock()
	if previous != nil && previous.token != "" {
		go v.logout(previous.token)
	}
}

func (v *Vault) Rejected() bool { v.mu.Lock(); defer v.mu.Unlock(); return v.rejected }
func (v *Vault) LastSync() int64 {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.current == nil {
		return 0
	}
	return v.current.synced
}
func (v *Vault) Unreadable() int {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.current == nil {
		return 0
	}
	return len(v.current.records) - len(v.current.items)
}

// Search returns only summaries. Full records and TOTP require explicit reads.
func (v *Vault) Search(query string) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	s := v.current
	if s == nil {
		return "", errLocked
	}
	type summary struct {
		ID, Name, Kind, Folder, Project, Environment string
		Archived, Reprompt                           bool
	}
	result := []summary{}
	query = strings.ToLower(query)
	for _, r := range s.records {
		it, ok := s.items[r.ID]
		if !ok || !strings.Contains(strings.ToLower(strings.Join([]string{it.Name, it.Folder, it.Project, it.Username, strings.Join(it.URLs, " ")}, " ")), query) {
			continue
		}
		result = append(result, summary{r.ID, it.Name, it.Kind, it.Folder, it.Project, it.Environment, it.Archived, it.Reprompt})
	}
	data, err := json.Marshal(result)
	return string(data), err
}

func (v *Vault) item(key, password string) (vault.Item, error) {
	if v.current == nil {
		return vault.Item{}, errLocked
	}
	it, ok := v.current.items[key]
	if !ok {
		return vault.Item{}, errRecord
	}
	if it.Reprompt {
		id, err := vault.UnwrapIdentity(v.current.wrapped, password)
		if err != nil || id.Recipient().String() != v.current.id.Recipient().String() {
			return vault.Item{}, errPassword
		}
	}
	return it, nil
}

func (v *Vault) Read(key, password string) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	it, err := v.item(key, password)
	if err != nil {
		return "", err
	}
	data, err := json.Marshal(it)
	return string(data), err
}

func (v *Vault) Code(key string, unixSeconds int64, password string) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	it, err := v.item(key, password)
	if err != nil {
		return "", err
	}
	if it.TOTP == "" {
		return "", errRecord
	}
	code, err := vault.TOTPCode(it.TOTP, time.Unix(unixSeconds, 0))
	if err != nil {
		return "", errors.New("invalid TOTP configuration")
	}
	return code, nil
}
