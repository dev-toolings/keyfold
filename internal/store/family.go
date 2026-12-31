package store

import (
	"bytes"
	"database/sql"
	"errors"
)

// Family is absent unless the installation explicitly enables sharing and
// changes membership. Only encrypted item envelopes and access metadata live here.
func (s *Store) Family() ([]byte, error) {
	data, err := setting(s.db, "family")
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return data, err
}

func (s *Store) SaveFamily(previous, next []byte) error {
	return s.write(func(tx *sql.Tx) error {
		data, err := setting(tx, "family")
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if !bytes.Equal(data, previous) {
			return ErrConflict
		}
		return putSetting(tx, "family", next)
	})
}
