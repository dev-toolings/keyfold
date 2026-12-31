package store

import (
	"database/sql"
	"time"
)

// Machine is the owner-visible scope and last activity. Project is an opaque
// identifier. A workload receives no owner, deposit or decryption authority.
type Machine struct {
	ID          string     `json:"id"`
	Project     string     `json:"project"`
	Environment string     `json:"environment"`
	Operation   string     `json:"operation"`
	Expires     time.Time  `json:"expires"`
	State       string     `json:"state"`
	Changed     time.Time  `json:"changed"`
	LastUsed    *time.Time `json:"lastUsed,omitempty"`
	Uses        int64      `json:"uses"`
}

// Only installations that opted into machine checks create this table.
func (s *Store) ensureMachines() error {
	_, err := s.db.Exec(`CREATE TABLE IF NOT EXISTS machines (
 id TEXT PRIMARY KEY, project TEXT NOT NULL, environment TEXT NOT NULL,
 operation TEXT NOT NULL, expires INTEGER NOT NULL, token_hash TEXT NOT NULL,
 state TEXT NOT NULL, changed INTEGER NOT NULL, last_used INTEGER,
 uses INTEGER NOT NULL DEFAULT 0
 ) STRICT`)
	return err
}

func (m Machine) ValidScope() bool {
	if !ValidID(m.ID) || !ValidID(m.Project) {
		return false
	}
	switch m.Environment {
	case "prod", "preprod", "local":
	default:
		return false
	}
	switch m.Operation {
	case "terraform.plan", "kubernetes.sync", "ansible.lookup":
		return true
	}
	return false
}

func (s *Store) ChangeMachine(action string, m Machine, hash string, now time.Time) error {
	if !ValidID(m.ID) {
		return ErrConflict
	}
	if err := s.ensureMachines(); err != nil {
		return err
	}
	var result sql.Result
	var err error
	switch action {
	case "enroll":
		if len(hash) != 64 || !m.ValidScope() || !m.Expires.After(now) || m.Expires.After(now.Add(30*24*time.Hour)) {
			return ErrConflict
		}
		result, err = s.db.Exec(`INSERT INTO machines(id,project,environment,operation,expires,token_hash,state,changed)
   VALUES(?,?,?,?,?,?,'enabled',?) ON CONFLICT(id) DO NOTHING`, m.ID, m.Project, m.Environment, m.Operation, m.Expires.UnixNano(), hash, now.UnixNano())
	case "rotate":
		if len(hash) != 64 {
			return ErrConflict
		}
		result, err = s.db.Exec(`UPDATE machines SET token_hash=?,state='enabled',changed=? WHERE id=? AND state!='revoked' AND expires>?`, hash, now.UnixNano(), m.ID, now.UnixNano())
	case "disable", "revoke":
		result, err = s.db.Exec(`UPDATE machines SET token_hash='',state=?,changed=? WHERE id=? AND state!='revoked'`, action+"d", now.UnixNano(), m.ID)
	default:
		return ErrConflict
	}
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n != 1 {
		return ErrConflict
	}
	return err
}

// AuthorizeMachine checks one exact tuple and records use atomically.
// A check is never a session or transferable proof.
func (s *Store) AuthorizeMachine(m Machine, hash string, now time.Time) (bool, error) {
	if !m.ValidScope() || len(hash) != 64 {
		return false, nil
	}
	if err := s.ensureMachines(); err != nil {
		return false, err
	}
	r, err := s.db.Exec(`UPDATE machines SET last_used=?,uses=uses+1
 WHERE id=? AND project=? AND environment=? AND operation=? AND state='enabled' AND token_hash=? AND expires>?`,
		now.UnixNano(), m.ID, m.Project, m.Environment, m.Operation, hash, now.UnixNano())
	if err != nil {
		return false, err
	}
	n, err := r.RowsAffected()
	return n == 1, err
}

func (s *Store) Machines() ([]Machine, error) {
	if err := s.ensureMachines(); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(`SELECT id,project,environment,operation,expires,state,changed,last_used,uses FROM machines ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Machine{}
	for rows.Next() {
		var m Machine
		var expires, changed int64
		var last sql.NullInt64
		if err := rows.Scan(&m.ID, &m.Project, &m.Environment, &m.Operation, &expires, &m.State, &changed, &last, &m.Uses); err != nil {
			return nil, err
		}
		m.Expires = time.Unix(0, expires).UTC()
		m.Changed = time.Unix(0, changed).UTC()
		if last.Valid {
			stamp := time.Unix(0, last.Int64).UTC()
			m.LastUsed = &stamp
		}
		list = append(list, m)
	}
	return list, rows.Err()
}
