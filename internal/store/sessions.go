package store

import (
	"database/sql"
	"time"
)

// Sessions live in the database so that a server restart, such as a
// deployment, keeps the clients unlocked. Each one is keyed by the SHA-256 of
// its token: the caller hashes it, and the database never holds a token a
// reader could replay.

// AddSession opens a session that ends at expires at the latest, and once
// unused for longer than idle; an idle of zero sets no such limit.
func (s *Store) AddSession(tokenHash string, now, expires time.Time, idle time.Duration) error {
	return s.AddClientSession(tokenHash, now, expires, idle, "unknown", "", SessionAgent{})
}

// SessionAgent contains display labels only. Neither label identifies a device.
type SessionAgent struct {
	Browser  string `json:"browser,omitempty"`
	Platform string `json:"platform,omitempty"`
}

func (a SessionAgent) remember(tx *sql.Tx, tokenHash string) error {
	if a == (SessionAgent{}) {
		return nil
	}
	// Fill gaps on the next authenticated request from an older session.
	// A later request must not relabel an already identified login.
	_, err := tx.Exec(`INSERT INTO session_agents(token_hash,browser,platform) VALUES(?,?,?)
 ON CONFLICT(token_hash) DO UPDATE SET
 browser=coalesce(nullif(browser,''),excluded.browser),
 platform=coalesce(nullif(platform,''),excluded.platform)
 WHERE (browser='' AND excluded.browser<>'') OR (platform='' AND excluded.platform<>'')`,
		tokenHash, a.Browser, a.Platform)
	return err
}

// AddClientSession groups a browser with its previous login only if that
// session is still live. The client cannot choose an arbitrary device ID.
func (s *Store) AddClientSession(tokenHash string, now, expires time.Time, idle time.Duration, client, previous string, agent SessionAgent) error {
	return s.write(func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO sessions (token_hash, last_used, expires, idle) VALUES (?, ?, ?, ?)`, tokenHash, now.UnixNano(), expires.UnixNano(), int64(idle))
		if err != nil {
			return err
		}
		_, err = tx.Exec(`INSERT INTO session_info (token_hash,id,device,client,created)
 VALUES (?1,lower(hex(randomblob(16))),coalesce(
 (SELECT device FROM session_info JOIN sessions USING(token_hash)
 WHERE token_hash=?2 AND client='web' AND expires>?3 AND idle=0),lower(hex(randomblob(16)))),?4,?3)`,
			tokenHash, previous, now.UnixNano(), client)
		if err != nil {
			return err
		}
		return agent.remember(tx, tokenHash)
	})
}

// TouchSession drops the sessions past their end or their idle limit, then
// reports whether tokenHash is among those left and marks it used at now.
func (s *Store) TouchSession(tokenHash string, now time.Time) (bool, error) {
	return s.TouchClientSession(tokenHash, now, SessionAgent{})
}

func (s *Store) TouchClientSession(tokenHash string, now time.Time, agent SessionAgent) (bool, error) {
	live := false
	err := s.write(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`DELETE FROM sessions WHERE expires <= ?1 OR (idle > 0 AND last_used + idle < ?1)`,
			now.UnixNano()); err != nil {
			return err
		}
		res, err := tx.Exec(`UPDATE sessions SET last_used = ? WHERE token_hash = ?`, now.UnixNano(), tokenHash)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		live = n == 1
		if !live {
			return nil
		}
		return agent.remember(tx, tokenHash)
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

// Older sessions have no known creation time or client. Give each its own
// opaque device and session IDs without exposing or changing its credential.
const sessionSchema = `
CREATE TABLE IF NOT EXISTS session_info (
 token_hash TEXT PRIMARY KEY REFERENCES sessions(token_hash) ON DELETE CASCADE,
 id TEXT UNIQUE NOT NULL, device TEXT NOT NULL, client TEXT NOT NULL, created INTEGER
) STRICT;
INSERT INTO session_info (token_hash,id,device,client)
SELECT token_hash, lower(hex(randomblob(16))), lower(hex(randomblob(16))), 'unknown'
FROM sessions WHERE token_hash NOT IN (SELECT token_hash FROM session_info);
CREATE TABLE IF NOT EXISTS session_agents (
 token_hash TEXT PRIMARY KEY REFERENCES sessions(token_hash) ON DELETE CASCADE,
 browser TEXT NOT NULL, platform TEXT NOT NULL
) STRICT;
`

// SessionInfo is the public view of one active session. Device identifies
// logins connected by a still-live browser cookie, never a hardware ID.
type SessionInfo struct {
	SessionAgent
	ID      string     `json:"id"`
	Device  string     `json:"device"`
	Client  string     `json:"client"`
	Current bool       `json:"current"`
	Created *time.Time `json:"created"`
	Active  time.Time  `json:"active"`
	Expires time.Time  `json:"expires"`
}

func (s *Store) Sessions(current string, now time.Time) ([]SessionInfo, error) {
	// Before session_info, only browser cookies had no idle limit. Infer the
	// display category without changing the original login or device grouping.
	rows, err := s.db.Query(`SELECT id, device,
 CASE WHEN client='unknown' AND created IS NULL THEN iif(idle=0,'web','api') ELSE client END,
 coalesce(browser,''), coalesce(platform,''), token_hash = ?, created, last_used,
 CASE WHEN idle > 0 THEN min(expires,last_used + idle) ELSE expires END
 FROM sessions JOIN session_info USING(token_hash) LEFT JOIN session_agents USING(token_hash)
 WHERE expires > ? AND (idle = 0 OR last_used + idle >= ?)
 ORDER BY last_used DESC, id`, current, now.UnixNano(), now.UnixNano())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []SessionInfo{}
	for rows.Next() {
		var row SessionInfo
		var created sql.NullInt64
		var active, expires int64
		if err := rows.Scan(&row.ID, &row.Device, &row.Client, &row.Browser, &row.Platform, &row.Current, &created, &active, &expires); err != nil {
			return nil, err
		}
		if created.Valid {
			v := time.Unix(0, created.Int64).UTC()
			row.Created = &v
		}
		row.Active = time.Unix(0, active).UTC()
		row.Expires = time.Unix(0, expires).UTC()
		list = append(list, row)
	}
	return list, rows.Err()
}

// RevokeSessions preserves the calling session and checks its validity again
// inside the deletion statement, in case another device just revoked it.
func (s *Store) RevokeSessions(current, device string, now time.Time) (int64, error) {
	res, err := s.db.Exec(`DELETE FROM sessions WHERE token_hash <> ?1
 AND EXISTS(SELECT 1 FROM sessions WHERE token_hash=?1 AND expires>?3 AND (idle=0 OR last_used+idle>=?3))
 AND (?2='others' OR token_hash IN (SELECT token_hash FROM session_info WHERE device=?2))`, current, device, now.UnixNano())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// EndSessions invalidates an account's server sessions on deprovisioning.
// It does not erase the owner's private records.
func (s *Store) EndSessions() error {
	_, err := s.db.Exec("DELETE FROM sessions")
	return err
}
