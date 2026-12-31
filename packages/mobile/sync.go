package mobile

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"keyfold/internal/vault"
)

const maxCache = 128 << 20

var (
	errConflict = errors.New("record changed, synchronize before editing")
	errRejected = errors.New("session rejected, sign in online")
	errOffline  = errors.New("server unreachable")
	errResponse = errors.New("invalid server response")
)

func (v *Vault) request(method, path, token, code string, in, out any, match ...string) error {
	var body bytes.Buffer
	if in != nil {
		if err := json.NewEncoder(&body).Encode(in); err != nil {
			return errResponse
		}
	}
	req, err := http.NewRequest(method, v.origin+"/api/v1/"+path, &body)
	if err != nil {
		return errResponse
	}
	if len(match) > 0 && match[0] == "*" {
		req.Header.Set("If-None-Match", "*")
	} else if len(match) > 0 {
		req.Header.Set("If-Match", match[0])
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if code != "" {
		req.Header.Set("X-TOTP-Code", code)
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := v.http.Do(req)
	if err != nil {
		return errOffline
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case 401, 403:
		return errRejected
	case 412:
		return errConflict
	case 429:
		return errors.New("too many attempts, try again later")
	case 200, 204:
	default:
		return errResponse
	}
	if out == nil {
		return nil
	}
	limit := int64(1 << 20)
	if path == "items" {
		limit = maxCache
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return errOffline
	}
	if int64(len(data)) > limit || json.Unmarshal(data, out) != nil {
		return errResponse
	}
	return nil
}

func (v *Vault) logout(token string) {
	_ = v.request("POST", "lock", token, "", nil, nil)
}

// SignIn validates a new server identity before replacing the local session.
// A successful sign-in alone never advances the last sync time.
func (v *Vault) SignIn(password, code string) error {
	v.network.Lock()
	defer v.network.Unlock()
	v.mu.Lock()
	gen := v.generation
	previous := v.current
	v.mu.Unlock()
	var wrapped struct {
		Identity  []byte
		Recipient string
	}
	if err := v.request("GET", "identity", "", code, nil, &wrapped); err != nil {
		return err
	}
	id, err := vault.UnwrapIdentity(wrapped.Identity, password)
	if err != nil || id.Recipient().String() != wrapped.Recipient || previous != nil && previous.id.Recipient().String() != wrapped.Recipient {
		return errPassword
	}
	var challenge struct {
		ID         string
		Ciphertext []byte
	}
	if err := v.request("POST", "challenge", "", "", nil, &challenge); err != nil {
		return err
	}
	answer, err := vault.Decrypt(challenge.Ciphertext, id)
	if err != nil || len(answer) != 32 || challenge.ID == "" {
		return errResponse
	}
	var session struct{ Token string }
	if err := v.request("POST", "session", "", "", map[string]any{"id": challenge.ID, "answer": answer}, &session); err != nil {
		return err
	}
	if session.Token == "" {
		return errResponse
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if gen != v.generation {
		go v.logout(session.Token)
		return errLocked
	}
	next := &state{id: id, wrapped: wrapped.Identity, token: session.Token}
	if previous != nil {
		if previous.token != "" {
			go v.logout(previous.token)
		}
		next.items, next.records, next.synced = previous.items, previous.records, previous.synced
	}
	v.current = next
	v.generation++
	v.rejected = false
	return nil
}

// Sync returns an authenticated snapshot with only wrapped identity and
// encrypted records. The native host commits it atomically after success.
func (v *Vault) Sync() ([]byte, error) {
	v.network.Lock()
	defer v.network.Unlock()
	v.mu.Lock()
	s := v.current
	v.mu.Unlock()
	if s == nil {
		return nil, errLocked
	}
	if s.token == "" {
		return nil, errors.New("sign in before synchronizing")
	}
	var records []record
	if err := v.request("GET", "items", s.token, "", nil, &records); err != nil {
		v.observe(s, err)
		return nil, err
	}
	items, err := decode(s.id, records)
	if err != nil {
		return nil, err
	}
	now := time.Now().Unix()
	out, err := encodeSnapshot(s.id, snapshot{Server: v.origin, Identity: s.wrapped, Records: records, Synced: now})
	if err != nil {
		return nil, err
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if s != v.current {
		return nil, errLocked
	}
	s.synced, s.items, s.records = now, items, records
	return out, nil
}

func (v *Vault) observe(s *state, err error) {
	if err != errRejected {
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.current == s {
		v.current = nil
		v.rejected = true
		v.generation++
	}
}

// UpdateValue changes a login, token or note online using the exact revision
// read by the host. Call Sync afterwards to refresh the persisted snapshot.
func (v *Vault) UpdateValue(key, value, password string) error {
	v.network.Lock()
	defer v.network.Unlock()
	return v.updateValue(key, value, password)
}
func (v *Vault) updateValue(key, value, password string) error {
	v.mu.Lock()
	s := v.current
	it, err := v.item(key, password)
	v.mu.Unlock()
	if err != nil {
		return err
	}
	if s.token == "" {
		return errOffline
	}
	if it.Kind != "login" && it.Kind != "token" && it.Kind != "note" {
		return errRecord
	}
	for i, r := range s.records {
		if r.ID != key {
			continue
		}
		it.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
		it = vault.WithValue(it, value, it.UpdatedAt)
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
		if err := v.request("PUT", "items/"+key, s.token, "", map[string]any{"ciphertext": ct}, nil, r.ETag); err != nil {
			v.observe(s, err)
			return err
		}
		v.mu.Lock()
		defer v.mu.Unlock()
		if s == v.current {
			sum := sha256.Sum256(ct)
			s.records[i] = record{ID: key, ETag: hex.EncodeToString(sum[:]), Ciphertext: ct}
			s.items[key] = it
		}
		return nil
	}
	return errRecord
}

func encodeSnapshot(id vault.Identity, cache snapshot) ([]byte, error) {
	data, err := json.Marshal(cache)
	if err != nil {
		return nil, errSnapshot
	}
	out, err := json.Marshal(envelope{Data: data, MAC: snapshotMAC(id, data)})
	if err != nil || len(out) > maxCache {
		return nil, errSnapshot
	}

	return out, nil
}

// DeviceCopy binds a second cache to a device-generated high entropy secret.
// Keep the original password wrapper for protected item prompts.
func (v *Vault) DeviceCopy(secret string) ([]byte, error) {
	if len(secret) < 32 {
		return nil, errors.New("device secret too short")
	}
	v.mu.Lock()
	s := v.current
	if s == nil || s.synced == 0 {
		v.mu.Unlock()
		return nil, errLocked
	}
	cache := snapshot{Server: v.origin, Master: s.wrapped, Records: append([]record{}, s.records...), Synced: s.synced}
	v.mu.Unlock()
	var err error
	cache.Identity, err = vault.WrapIdentity(s.id, secret)
	if err != nil {
		return nil, errSnapshot
	}
	out, err := encodeSnapshot(s.id, cache)
	v.mu.Lock()
	defer v.mu.Unlock()
	if s != v.current || s.synced != cache.Synced {
		return nil, errLocked
	}
	return out, err
}
