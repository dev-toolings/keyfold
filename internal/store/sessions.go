package store

import (
	"database/sql"
	"time"
)

// Sessions live in the database so that a server restart, such as a
// deployment, keeps the clients unlocked. Each one is keyed by the SHA-256 of
// its token: the caller hashes it, and the database never holds a token a
// reader could replay.

// AddSession opens a session that ends at expires at the latest.
func (s *Store) AddSession(tokenHash string, now, expires time.Time) error {
	_, err := s.db.Exec(`INSERT INTO sessions (token_hash, last_used, expires) VALUES (?, ?, ?)`,
		tokenHash, now.UnixNano(), expires.UnixNano())
	return err
}

// TouchSession drops the sessions unused for longer than idle or past their
// end, then reports whether tokenHash is among those left and marks it used at now.
func (s *Store) TouchSession(tokenHash string, now time.Time, idle time.Duration) (bool, error) {
	live := false
	err := s.write(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`DELETE FROM sessions WHERE last_used < ? OR expires <= ?`,
			now.Add(-idle).UnixNano(), now.UnixNano()); err != nil {
			return err
		}
		res, err := tx.Exec(`UPDATE sessions SET last_used = ? WHERE token_hash = ?`, now.UnixNano(), tokenHash)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		live = n == 1
		return err
	})
	return live && err == nil, err
}

// DeleteSession closes a session. Closing a missing one is not an error.
func (s *Store) DeleteSession(tokenHash string) error {
	_, err := s.db.Exec(`DELETE FROM sessions WHERE token_hash = ?`, tokenHash)
	return err
}

// SessionCount returns the number of sessions stored, expired ones included
// until the next TouchSession drops them.
func (s *Store) SessionCount() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT count(*) FROM sessions`).Scan(&n)
	return n, err
}
