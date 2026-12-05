package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const rekeyFile = "rekey.json"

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
	ErrNotConverted = errors.New("item or attachment files still use the old key: run kf rekey again")
	// ErrNoRekey means there is no conversion to finish.
	ErrNoRekey = errors.New("no key conversion in progress")
)

// Rekey is a key conversion in progress: the new identity, wrapped with the
// master password, and its recipient. It stays on disk until FinishRekey has
// replaced the vault key, so the new key is never lost halfway.
type Rekey struct {
	Identity  []byte `json:"identity"`
	Recipient string `json:"recipient"`
}

// PendingRekey returns the key conversion in progress, or nil.
func (s *Store) PendingRekey() (*Rekey, error) {
	data, err := os.ReadFile(filepath.Join(s.dir, rekeyFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var k Rekey
	if err := json.Unmarshal(data, &k); err != nil {
		return nil, fmt.Errorf("%s: %w", rekeyFile, err)
	}
	return &k, nil
}

// PostQuantumOnly reports whether item and attachment files must be
// encrypted to a hybrid key: the vault has one, or is converting to one.
func (s *Store) PostQuantumOnly() (bool, error) {
	if _, err := os.Stat(filepath.Join(s.dir, rekeyFile)); err == nil {
		return true, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	rcpt, err := os.ReadFile(filepath.Join(s.dir, recipientFile))
	if err != nil {
		return false, err
	}
	return strings.HasPrefix(string(rcpt), "age1pq1"), nil
}

// StartRekey records the new key and revokes every deposit key, since each
// one pins the old recipient. Starting again with the same key does nothing.
// It returns how many deposit keys it revoked.
func (s *Store) StartRekey(k Rekey) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cur, err := s.PendingRekey(); err != nil {
		return 0, err
	} else if cur != nil {
		if cur.Recipient == k.Recipient && bytes.Equal(cur.Identity, k.Identity) {
			return 0, nil
		}
		return 0, ErrRekeyPending
	}
	files, err := filepath.Glob(s.depositPath("*.*.age"))
	if err != nil {
		return 0, err
	}
	if len(files) > countCatalog(files) {
		return 0, ErrDepositsWaiting
	}
	keys, err := s.depositKeys()
	if err != nil {
		return 0, err
	}
	if len(keys) > 0 {
		if err := s.writeDepositKeys([]DepositKey{}); err != nil {
			return 0, err
		}
		for _, f := range files { // only catalogs are left
			if err := remove(f); err != nil && !errors.Is(err, os.ErrNotExist) {
				return 0, err
			}
		}
	}
	data, err := json.Marshal(k)
	if err != nil {
		return 0, err
	}
	return len(keys), writeAtomic(filepath.Join(s.dir, rekeyFile), bytes.NewReader(data))
}

// FinishRekey makes the pending key the vault key once no item or attachment
// is left on the old one. The recipient goes first: after a crash between the
// two writes, a client holding the pending identity still answers the
// challenge, and a retry finishes. The pending file goes last.
func (s *Store) FinishRekey() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	k, err := s.PendingRekey()
	if err != nil {
		return err
	}
	if k == nil {
		return ErrNoRekey
	}
	left := 0
	for _, sub := range []string{itemsDir, blobsDir} {
		files, err := filepath.Glob(filepath.Join(s.dir, sub, "*.age"))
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
	}
	if left > 0 {
		return fmt.Errorf("%d %w", left, ErrNotConverted)
	}
	if err := writeAtomic(filepath.Join(s.dir, recipientFile), strings.NewReader(k.Recipient+"\n")); err != nil {
		return err
	}
	if err := writeAtomic(filepath.Join(s.dir, identityFile), bytes.NewReader(k.Identity)); err != nil {
		return err
	}
	return remove(filepath.Join(s.dir, rekeyFile))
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
