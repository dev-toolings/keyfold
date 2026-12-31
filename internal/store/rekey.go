package store

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// HeaderSize bounds the age header PostQuantum reads: one hybrid stanza takes
// about 1.6 KiB.
const HeaderSize = 8 << 10

var (
	// ErrRekeyPending refuses what would break a key conversion in progress.
	ErrRekeyPending = errors.New("a key conversion is in progress: run kf rekey to finish it")
	// ErrDepositsWaiting refuses a conversion while deposits wait for review:
	// they are encrypted to the old key.
	ErrDepositsWaiting = errors.New("deposits wait for review: accept or reject them before converting the vault key")
	// ErrNotConverted refuses to finish a conversion that left files on the old key.
	ErrNotConverted = errors.New("items or attachments still use the old key: run kf rekey again")
	// ErrNoRekey means there is no conversion to finish.
	ErrNoRekey = errors.New("no key conversion in progress")
)

// Rekey is a key conversion in progress: the new identity, wrapped with the
// master password, and its recipient. It stays stored until FinishRekey has
// replaced the vault key, so the new key is never lost halfway.
type Rekey struct {
	Identity  []byte `json:"identity"`
	Recipient string `json:"recipient"`
}

// PendingRekey returns the key conversion in progress, or nil.
func (s *Store) PendingRekey() (*Rekey, error) {
	return pendingRekey(s.db)
}

func pendingRekey(q querier) (*Rekey, error) {
	data, err := setting(q, settingRekey)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var k Rekey
	if err := json.Unmarshal(data, &k); err != nil {
		return nil, fmt.Errorf("pending key conversion: %w", err)
	}
	return &k, nil
}

// PostQuantumOnly reports whether items and attachments must be encrypted to
// a hybrid key: the vault has one, or is converting to one.
func (s *Store) PostQuantumOnly() (bool, error) {
	if k, err := s.PendingRekey(); err != nil || k != nil {
		return k != nil, err
	}
	rcpt, err := setting(s.db, settingRecipient)
	if err != nil {
		return false, notExist(err)
	}
	return strings.HasPrefix(string(rcpt), "age1pq1"), nil
}

// StartRekey records the new key and revokes every deposit key, since each
// one pins the old recipient. Starting again with the same key does nothing.
// It returns how many deposit keys it revoked.
func (s *Store) StartRekey(k Rekey) (int, error) {
	revoked := 0
	err := s.write(func(tx *sql.Tx) error {
		if cur, err := pendingRekey(tx); err != nil {
			return err
		} else if cur != nil {
			if cur.Recipient == k.Recipient && bytes.Equal(cur.Identity, k.Identity) {
				return nil
			}
			return ErrRekeyPending
		}
		if err := expireTrash(tx, time.Now()); err != nil {
			return err
		}
		var hasTrash bool
		if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM trash)").Scan(&hasTrash); err != nil {
			return err
		}
		if hasTrash {
			return ErrTrashNotEmpty
		}
		var waiting int
		if err := tx.QueryRow(`SELECT count(*) FROM deposits`).Scan(&waiting); err != nil {
			return err
		}
		if waiting > 0 {
			return ErrDepositsWaiting
		}
		res, err := tx.Exec(`DELETE FROM deposit_keys`) // their catalogs go with them
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		data, err := json.Marshal(k)
		if err != nil {
			return err
		}
		revoked = int(n)
		return putSetting(tx, settingRekey, data)
	})
	return revoked, err
}

// FinishRekey makes the pending key the vault key once no item or attachment
// is left on the old one, and closes every session: a client that unlocked
// with the old identity must unlock again. All of it is one transaction.
func (s *Store) FinishRekey() error {
	return s.write(func(tx *sql.Tx) error {
		k, err := pendingRekey(tx)
		if err != nil {
			return err
		}
		if k == nil {
			return ErrNoRekey
		}
		left := 0
		rows, err := tx.Query(`SELECT ciphertext FROM items`)
		if err != nil {
			return err
		}
		for rows.Next() {
			var c []byte
			if err := rows.Scan(&c); err != nil {
				rows.Close()
				return err
			}
			if !PostQuantum(c[:min(len(c), HeaderSize)]) {
				left++
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		files, err := filepath.Glob(filepath.Join(s.dir, blobsDir, "*.age"))
		if err != nil {
			return err
		}
		for _, f := range files {
			pq, err := fileIsPostQuantum(f)
			if errors.Is(err, os.ErrNotExist) {
				continue // deleted since the listing
			}
			if err != nil {
				return err
			}
			if !pq {
				left++
			}
		}
		if left > 0 {
			return fmt.Errorf("%d %w", left, ErrNotConverted)
		}
		if err := putSetting(tx, settingRecipient, []byte(k.Recipient)); err != nil {
			return err
		}
		if err := putSetting(tx, settingIdentity, k.Identity); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM settings WHERE name = ?`, settingRekey); err != nil {
			return err
		}
		_, err = tx.Exec(`DELETE FROM sessions`)
		return err
	})
}

func fileIsPostQuantum(path string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	head := make([]byte, HeaderSize)
	n, err := io.ReadFull(f, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return false, err
	}
	return PostQuantum(head[:n]), nil
}

// PostQuantum reports whether the age file starting with b wraps its file key
// to hybrid ML-KEM-768 + X25519 recipients only. b must hold the whole header.
func PostQuantum(b []byte) bool {
	lines := strings.Split(string(b), "\n")
	if lines[0] != "age-encryption.org/v1" {
		return false
	}
	stanzas := 0
	for _, l := range lines[1:] {
		if strings.HasPrefix(l, "---") {
			return stanzas > 0
		}
		if args, ok := strings.CutPrefix(l, "-> "); ok {
			if f := strings.Fields(args); len(f) == 0 || f[0] != "mlkem768x25519" {
				return false
			}
			stanzas++
		}
	}
	return false
}
