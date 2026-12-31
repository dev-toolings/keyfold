package store

import (
	"bytes"
	"database/sql"
	"errors"
)

const settingWebAuthn = "webauthn"

// WebAuthn stores the owner’s public credentials and authenticator counters.
func (s *Store) WebAuthn() ([]byte, error) {
	data, err := setting(s.db, settingWebAuthn)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return data, err
}

// SaveWebAuthn rejects stale authorizations and concurrent credential changes.
func (s *Store) SaveWebAuthn(previous, next []byte, secret string) error {
	return s.write(func(tx *sql.Tx) error {
		raw, err := setting(tx, settingWebAuthn)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if !bytes.Equal(raw, previous) {
			return ErrConflict
		}
		factor, err := s.readTOTP(tx)
		if err != nil {
			return err
		}
		if !factor.Enabled || factor.Secret != secret {
			return ErrConflict
		}
		return putSetting(tx, settingWebAuthn, next)
	})
}
