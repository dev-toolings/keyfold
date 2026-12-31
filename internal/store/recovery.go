package store

import (
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
)

// Verifiers are bound to a single enrollment. A change to the factor makes
// previous sets unusable even if a legacy client disables TOTP.
const settingRecovery = "totp_recovery"

func verifier(secret, code string) [32]byte {
	return sha256.Sum256([]byte("keyfold recovery\x00" + secret + "\x00" + code))
}

// ReplaceRecoveryCodes stores only digests of random 128-bit codes.
func (s *Store) ReplaceRecoveryCodes(secret string, codes []string) error {
	hashes := make([][32]byte, len(codes))
	for i, code := range codes {
		hashes[i] = verifier(secret, code)
	}
	return saveRecovery(s.db, hashes)
}

func saveRecovery(q querier, hashes [][32]byte) error {
	data, err := json.Marshal(hashes)
	if err != nil {
		return err
	}
	return putSetting(q, settingRecovery, data)
}

// ConsumeRecoveryCode removes the matching verifier in the same transaction
// as its lookup. A retry or competing request cannot reuse it.
func (s *Store) ConsumeRecoveryCode(secret, code string) (bool, error) {
	want := verifier(secret, code)
	used := false
	err := s.write(func(tx *sql.Tx) error {
		raw, err := setting(tx, settingRecovery)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		var hashes [][32]byte
		if err = json.Unmarshal(raw, &hashes); err != nil {
			return err
		}
		for i, h := range hashes {
			if subtle.ConstantTimeCompare(want[:], h[:]) == 1 {
				used = true
				return saveRecovery(tx, append(hashes[:i], hashes[i+1:]...))
			}
		}
		return nil
	})
	return used && err == nil, err
}
