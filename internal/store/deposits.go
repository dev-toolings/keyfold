package store

import (
	"database/sql"
	"errors"
	"time"
)

// Deposits are items an agent submits with a deposit key, without unlocking
// the vault: ciphertext for the vault recipient, kept apart from the items
// until the owner's client accepts them. A deposit key can also read the
// catalog the owner's client leaves for it: item names, never values.
//
// Revoking a key deletes its deposits and catalog with it: the tables cascade.
const (
	// MaxDepositKeys bounds the keys an owner can create.
	MaxDepositKeys = 20
	// MaxDepositsPerKey bounds the deposits waiting under one key.
	MaxDepositsPerKey = 500
)

// ErrDepositQuota means the key already has MaxDepositsPerKey deposits waiting.
var ErrDepositQuota = errors.New("too many deposits wait for review under this key")

// ErrNoDepositKey means the key was revoked, possibly while its request ran.
var ErrNoDepositKey = errors.New("no such deposit key")

// ErrDepositKeyQuota means the owner already has MaxDepositKeys keys.
var ErrDepositKeyQuota = errors.New("too many deposit keys")

// DepositKey is a deposit key as the server keeps it: the SHA-256 of its
// token, never the token, and the age recipient its catalog is encrypted to.
type DepositKey struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	TokenHash string    `json:"tokenHash"`
	Recipient string    `json:"recipient"`
	Created   time.Time `json:"created"`
}

// Deposit is one submission waiting for review.
type Deposit struct {
	KeyID      string
	ID         string
	Ciphertext []byte
	Created    time.Time
}

// DepositKeys returns the deposit keys, oldest first.
func (s *Store) DepositKeys() ([]DepositKey, error) {
	return depositKeys(s.db)
}

func depositKeys(q querier) ([]DepositKey, error) {
	rows, err := q.Query(`SELECT id, name, token_hash, recipient, created FROM deposit_keys ORDER BY rowid`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	keys := []DepositKey{}
	for rows.Next() {
		var k DepositKey
		var created int64
		if err := rows.Scan(&k.ID, &k.Name, &k.TokenHash, &k.Recipient, &created); err != nil {
			return nil, err
		}
		k.Created = time.Unix(0, created).UTC()
		keys = append(keys, k)
	}
	return keys, rows.Err()
}

func insertDepositKey(q querier, k DepositKey) error {
	_, err := q.Exec(`INSERT INTO deposit_keys (id, name, token_hash, recipient, created) VALUES (?, ?, ?, ?, ?)`,
		k.ID, k.Name, k.TokenHash, k.Recipient, k.Created.UnixNano())
	return err
}

// depositKeyExists reports whether the key id is stored.
func depositKeyExists(q querier, id string) (bool, error) {
	var one int
	err := q.QueryRow(`SELECT 1 FROM deposit_keys WHERE id = ?`, id).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// AddDepositKey stores a new key. k.ID must be valid and unused.
func (s *Store) AddDepositKey(k DepositKey) error {
	if !ValidID(k.ID) {
		return errors.New("invalid deposit key id")
	}
	return s.write(func(tx *sql.Tx) error {
		// A key made now would pin the recipient the conversion replaces.
		if k, err := pendingRekey(tx); err != nil {
			return err
		} else if k != nil {
			return ErrRekeyPending
		}
		var n int
		if err := tx.QueryRow(`SELECT count(*) FROM deposit_keys`).Scan(&n); err != nil {
			return err
		}
		if n >= MaxDepositKeys {
			return ErrDepositKeyQuota
		}
		if used, err := depositKeyExists(tx, k.ID); err != nil {
			return err
		} else if used {
			return errors.New("deposit key id already used")
		}
		return insertDepositKey(tx, k)
	})
}

// RemoveDepositKey revokes a key and deletes its deposits and catalog, in one
// transaction. Removing a missing key is not an error.
func (s *Store) RemoveDepositKey(id string) error {
	if !ValidID(id) {
		return errors.New("invalid deposit key id")
	}
	_, err := s.db.Exec(`DELETE FROM deposit_keys WHERE id = ?`, id)
	return err
}

// PutDeposit stores a deposit under keyID. It never overwrites: a deposit id
// already stored reports false and keeps the first one, so a client can retry
// with the same id without creating a copy.
func (s *Store) PutDeposit(keyID, id string, ciphertext []byte) (bool, error) {
	if !ValidID(keyID) || !ValidID(id) {
		return false, errors.New("invalid deposit id")
	}
	stored := false
	err := s.write(func(tx *sql.Tx) error {
		// Checked in the transaction RemoveDepositKey also writes in: a request
		// authenticated just before a revocation cannot write after it.
		if ok, err := depositKeyExists(tx, keyID); err != nil {
			return err
		} else if !ok {
			return ErrNoDepositKey
		}
		var one int
		if err := tx.QueryRow(`SELECT 1 FROM deposits WHERE key_id = ? AND id = ?`, keyID, id).Scan(&one); err == nil {
			return nil
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		var n int
		if err := tx.QueryRow(`SELECT count(*) FROM deposits WHERE key_id = ?`, keyID).Scan(&n); err != nil {
			return err
		}
		if n >= MaxDepositsPerKey {
			return ErrDepositQuota
		}
		if err := insertDeposit(tx, Deposit{KeyID: keyID, ID: id, Ciphertext: ciphertext, Created: time.Now()}); err != nil {
			return err
		}
		stored = true
		return nil
	})
	return stored, err
}

func insertDeposit(q querier, d Deposit) error {
	_, err := q.Exec(`INSERT INTO deposits (key_id, id, ciphertext, created) VALUES (?, ?, ?, ?)`,
		d.KeyID, d.ID, d.Ciphertext, d.Created.UnixNano())
	return err
}

// Deposits returns every deposit waiting for review, oldest first, then by
// key and id: two clients that move them at once take them in the same order.
func (s *Store) Deposits() ([]Deposit, error) {
	rows, err := s.db.Query(`SELECT key_id, id, ciphertext, created FROM deposits ORDER BY created, key_id, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Deposit{}
	for rows.Next() {
		var d Deposit
		var created int64
		if err := rows.Scan(&d.KeyID, &d.ID, &d.Ciphertext, &created); err != nil {
			return nil, err
		}
		d.Created = time.Unix(0, created).UTC()
		out = append(out, d)
	}
	return out, rows.Err()
}

// DeleteDeposit removes a deposit. A missing one is not an error: accepting a
// deposit twice, after a failure, must not fail.
func (s *Store) DeleteDeposit(keyID, id string) error {
	if !ValidID(keyID) || !ValidID(id) {
		return errors.New("invalid deposit id")
	}
	_, err := s.db.Exec(`DELETE FROM deposits WHERE key_id = ? AND id = ?`, keyID, id)
	return err
}

// PutCatalog replaces the catalog of a key that exists.
func (s *Store) PutCatalog(keyID string, ciphertext []byte) error {
	if !ValidID(keyID) {
		return errors.New("invalid deposit key id")
	}
	return s.write(func(tx *sql.Tx) error {
		if ok, err := depositKeyExists(tx, keyID); err != nil {
			return err
		} else if !ok {
			return ErrNoDepositKey
		}
		return putCatalog(tx, keyID, ciphertext, time.Now())
	})
}

func putCatalog(q querier, keyID string, ciphertext []byte, updated time.Time) error {
	_, err := q.Exec(`INSERT INTO catalogs (key_id, ciphertext, updated) VALUES (?, ?, ?)
		ON CONFLICT (key_id) DO UPDATE SET ciphertext = excluded.ciphertext, updated = excluded.updated`,
		keyID, ciphertext, updated.UnixNano())
	return err
}

// Catalog returns the catalog of a key and when it was written. A key whose
// owner has not opened the vault since its creation has none: os.ErrNotExist.
func (s *Store) Catalog(keyID string) ([]byte, time.Time, error) {
	if !ValidID(keyID) {
		return nil, time.Time{}, errors.New("invalid deposit key id")
	}
	var c []byte
	var updated int64
	err := s.db.QueryRow(`SELECT ciphertext, updated FROM catalogs WHERE key_id = ?`, keyID).Scan(&c, &updated)
	if err != nil {
		return nil, time.Time{}, notExist(err)
	}
	return c, time.Unix(0, updated).UTC(), nil
}
