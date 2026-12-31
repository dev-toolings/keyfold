package store

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"os"
	"time"
)

const trashSchema = `
CREATE TABLE IF NOT EXISTS trash (
 id TEXT PRIMARY KEY,
 ciphertext BLOB NOT NULL,
 version TEXT NOT NULL DEFAULT (lower(hex(randomblob(16)))),
 deleted INTEGER NOT NULL
) STRICT;
`

const retention = 30 * 24 * time.Hour

var ErrTrashNotEmpty = errors.New("restore or permanently delete the items in Trash before converting the vault key")

type Trashed struct {
	Entry
	Version string    `json:"version"`
	Expires time.Time `json:"expires"`
}

// ItemsVersion binds the client's name check to exactly the inventory it saw.
// Both id and ETag have fixed widths. Items returns rows in id order.
func ItemsVersion(entries []Entry) string {
	h := sha256.New()
	for _, e := range entries {
		h.Write([]byte(e.ID))
		h.Write([]byte(e.ETag))
	}
	return hex.EncodeToString(h.Sum(nil))
}

func expireTrash(tx *sql.Tx, now time.Time) error {
	_, err := tx.Exec("DELETE FROM trash WHERE deleted <= ?", now.Add(-retention).UnixNano())
	return err
}

func (s *Store) Trash(now time.Time) ([]Trashed, error) {
	entries := []Trashed{}
	err := s.write(func(tx *sql.Tx) error {
		if err := expireTrash(tx, now); err != nil {
			return err
		}
		rows, err := tx.Query("SELECT id,ciphertext,version,deleted FROM trash ORDER BY deleted DESC,id")
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var e Trashed
			var deleted int64
			if err := rows.Scan(&e.ID, &e.Ciphertext, &e.Version, &deleted); err != nil {
				return err
			}
			e.ETag = ETag(e.Ciphertext)
			e.Expires = time.Unix(0, deleted).UTC().Add(retention)
			entries = append(entries, e)
		}
		return rows.Err()
	})
	return entries, err
}

func (s *Store) MoveToTrash(id, ifMatch string, now time.Time) error {
	if !ValidID(id) {
		return errors.New("invalid item id")
	}
	return s.write(func(tx *sql.Tx) error {
		current, err := item(tx, id)
		if err != nil {
			return notExist(err)
		}
		if ifMatch != "" && ETag(current) != ifMatch {
			return ErrConflict
		}
		if k, err := pendingRekey(tx); err != nil {
			return err
		} else if k != nil {
			return ErrRekeyPending
		}
		if err := expireTrash(tx, now); err != nil {
			return err
		}
		res, err := tx.Exec("INSERT INTO trash(id,ciphertext,deleted) VALUES(?,?,?) ON CONFLICT(id) DO NOTHING", id, current, now.UnixNano())
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return ErrConflict
		}
		_, err = tx.Exec("DELETE FROM items WHERE id = ?", id)
		return err
	})
}

func (s *Store) RestoreTrash(id, version, inventory string, now time.Time) error {
	if inventory == "" {
		return ErrConflict
	}
	return s.consumeTrash(id, version, inventory, now)
}

func (s *Store) PurgeTrash(id, version string, now time.Time) error {
	return s.consumeTrash(id, version, "", now)
}

func (s *Store) consumeTrash(id, version, inventory string, now time.Time) error {
	return s.write(func(tx *sql.Tx) error {
		var current string
		err := tx.QueryRow("SELECT version FROM trash WHERE id=? AND deleted>?", id, now.Add(-retention).UnixNano()).Scan(&current)
		if errors.Is(err, sql.ErrNoRows) {
			return os.ErrNotExist
		}
		if err != nil {
			return err
		}
		if current != version {
			return ErrConflict
		}
		if inventory != "" {
			entries, err := items(tx)
			if err != nil {
				return err
			}
			if ItemsVersion(entries) != inventory {
				return ErrConflict
			}
			for _, e := range entries {
				if e.ID == id {
					return ErrConflict
				}
			}
			if _, err := tx.Exec("INSERT INTO items(id,ciphertext) SELECT id,ciphertext FROM trash WHERE id=?", id); err != nil {
				return err
			}
		}
		_, err = tx.Exec("DELETE FROM trash WHERE id=?", id)
		return err
	})
}
