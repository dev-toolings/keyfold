package store

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"database/sql"
	"encoding/json"
	"errors"
)

const factorPrefix = "keyfold:factor:v1:"

var errFactor = errors.New("login factor unavailable, check the configured key file")

func factorCipher(key []byte) (cipher.AEAD, error) {
	if len(key) != 32 {
		return nil, errFactor
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, errFactor
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func openFactor(data []byte, aead cipher.AEAD) (TOTP, error) {
	var factor TOTP
	if bytes.HasPrefix(data, []byte(factorPrefix)) {
		if aead == nil {
			return factor, errFactor
		}
		plain, err := aead.Open(nil, nil, data[len(factorPrefix):], []byte(factorPrefix))
		if err != nil {
			return factor, errFactor
		}
		data = plain
	} else if aead != nil {
		return factor, errFactor
	}
	if json.Unmarshal(data, &factor) != nil {
		return TOTP{}, errFactor
	}
	return factor, nil
}

// ProtectFactor runs under the startup lock before requests can read this
// store. Validate the existing record before changing it, including on restart
// after partial rotation. A disabled factor retains the encrypted marker.
func (s *Store) ProtectFactor(key, previous []byte) error {
	data, err := setting(s.db, settingTOTP)
	missing := errors.Is(err, sql.ErrNoRows)
	if err != nil && !missing {
		return err
	}
	sealed := bytes.HasPrefix(data, []byte(factorPrefix))
	if len(key) == 0 {
		if len(previous) != 0 || sealed {
			return errFactor
		}
		return nil
	}
	aead, err := factorCipher(key)
	if err != nil {
		return err
	}
	var state TOTP
	if sealed {
		if _, err = openFactor(data, aead); err == nil {
			s.factor = aead
			return nil
		}
		old, err := factorCipher(previous)
		if err != nil {
			return err
		}
		state, err = openFactor(data, old)
		if err != nil {
			return err
		}
	} else if !missing {
		state, err = openFactor(data, nil)
		if err != nil {
			return err
		}
	}
	if _, err = s.db.Exec("PRAGMA secure_delete = ON"); err != nil {
		return err
	}
	s.factor = aead
	return s.SetTOTP(state)
}

func (s *Store) readTOTP(q querier) (TOTP, error) {
	data, err := setting(q, settingTOTP)
	if errors.Is(err, sql.ErrNoRows) && s.factor == nil {
		return TOTP{}, nil
	}
	if err != nil {
		return TOTP{}, err
	}
	return openFactor(data, s.factor)
}

func (s *Store) storeFactor(q querier, t TOTP) error {
	data, err := json.Marshal(t)
	if err != nil {
		return err
	}
	if s.factor != nil {
		data = s.factor.Seal([]byte(factorPrefix), nil, data, []byte(factorPrefix))
	}
	return putSetting(q, settingTOTP, data)
}
