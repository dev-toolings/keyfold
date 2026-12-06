package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Layout 1 kept each record in its own file. The first Lock of this code
// copies them into the database (upgrade); restore still accepts a layout 1
// archive, which the next start imports the same way.
const (
	legacyIdentityFile  = "identity.age"
	legacyRecipientFile = "recipient.txt"
	legacyTOTPFile      = "totp.json"
	legacyRekeyFile     = "rekey.json"
	legacyItemsDir      = "items"
	legacyDepositsDir   = "deposits"
	legacyKeysFile      = "keys.json"
	legacyCatalogName   = "catalog"
)

// upgrade brings the directory to Layout. A layout 1 vault is imported in one
// transaction, then the version is written. The layout 1 files stay where
// they are and nothing reads them afterwards. After a crash between the two
// steps, the next import finds the vault in the database and skips.
func (s *Store) upgrade() error {
	path := filepath.Join(s.dir, versionFile)
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err == nil && strings.TrimSpace(string(data)) == strconv.Itoa(Layout) {
		return nil
	}
	if err := s.write(func(tx *sql.Tx) error { return importLayout1(s.dir, tx) }); err != nil {
		return fmt.Errorf("import the layout 1 files of %s: %w", s.dir, err)
	}
	return writeAtomic(path, strings.NewReader(strconv.Itoa(Layout)+"\n"))
}

// importLayout1 copies the layout 1 files of dir into an empty vault. A
// directory without an identity file holds no vault, and nothing is imported.
func importLayout1(dir string, tx *sql.Tx) error {
	if _, err := setting(tx, settingIdentity); err == nil {
		return nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	identity, err := os.ReadFile(filepath.Join(dir, legacyIdentityFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	recipient, err := os.ReadFile(filepath.Join(dir, legacyRecipientFile))
	if err != nil {
		return err
	}
	if err := putSetting(tx, settingIdentity, identity); err != nil {
		return err
	}
	if err := putSetting(tx, settingRecipient, []byte(strings.TrimSpace(string(recipient)))); err != nil {
		return err
	}
	for name, file := range map[string]string{settingTOTP: legacyTOTPFile, settingRekey: legacyRekeyFile} {
		data, err := os.ReadFile(filepath.Join(dir, file))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if err := putSetting(tx, name, data); err != nil {
			return err
		}
	}
	items, err := filepath.Glob(filepath.Join(dir, legacyItemsDir, "*.age"))
	if err != nil {
		return err
	}
	for _, f := range items {
		id := strings.TrimSuffix(filepath.Base(f), ".age")
		if !ValidID(id) {
			continue
		}
		data, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO items (id, ciphertext) VALUES (?, ?)`, id, data); err != nil {
			return err
		}
	}
	return importDeposits(filepath.Join(dir, legacyDepositsDir), tx)
}

// importDeposits copies the deposit keys, then the deposits and catalogs of
// the keys that exist, dated from their files. A file whose key is gone was
// left by a revocation cut short: nothing could read it, and it is skipped.
func importDeposits(dir string, tx *sql.Tx) error {
	data, err := os.ReadFile(filepath.Join(dir, legacyKeysFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var keys []DepositKey
	if err := json.Unmarshal(data, &keys); err != nil {
		return fmt.Errorf("%s: %w", legacyKeysFile, err)
	}
	known := map[string]bool{}
	for _, k := range keys {
		if err := insertDepositKey(tx, k); err != nil {
			return err
		}
		known[k.ID] = true
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.*.age"))
	if err != nil {
		return err
	}
	for _, f := range files {
		keyID, id, ok := strings.Cut(strings.TrimSuffix(filepath.Base(f), ".age"), ".")
		if !ok || !known[keyID] || (id != legacyCatalogName && !ValidID(id)) {
			continue
		}
		info, err := os.Stat(f)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		if id == legacyCatalogName {
			err = putCatalog(tx, keyID, data, info.ModTime())
		} else {
			err = insertDeposit(tx, Deposit{KeyID: keyID, ID: id, Ciphertext: data, Created: info.ModTime()})
		}
		if err != nil {
			return err
		}
	}
	return nil
}
