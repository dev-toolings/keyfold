package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"keyfold/internal/agent"
	"keyfold/internal/client"
	"keyfold/internal/store"
	"keyfold/internal/vault"
)

// cmdRekey converts the vault to a hybrid post-quantum key (ML-KEM-768 +
// X25519). The server keeps the new identity, wrapped with the master
// password, from the first step: an interrupted run resumes where it stopped.
func cmdRekey(c *client.Client, password func(string) (string, error), stderr io.Writer) error {
	var st struct {
		TOTP bool `json:"totp"`
	}
	if err := c.Do("GET", "/api/v1/status", nil, &st); err != nil {
		return err
	}
	pw, err := password("Master password: ")
	if err != nil {
		return err
	}
	if st.TOTP {
		if c.TOTP, err = password("TOTP code: "); err != nil {
			return err
		}
	}
	var resp struct {
		Identity  []byte       `json:"identity"`
		Recipient string       `json:"recipient"`
		Rekey     *store.Rekey `json:"rekey"`
	}
	err = c.Do("GET", "/api/v1/identity", nil, &resp)
	c.TOTP = "" // single use
	if err != nil {
		return err
	}
	old, err := vault.UnwrapIdentity(resp.Identity, pw)
	if err != nil {
		return err
	}
	var next vault.Identity
	var wrapped []byte
	if resp.Rekey != nil {
		if next, err = vault.UnwrapIdentity(resp.Rekey.Identity, pw); err != nil {
			return err
		}
		if next.Recipient().String() != resp.Rekey.Recipient {
			return errors.New("the pending identity does not match its recipient")
		}
		fmt.Fprintln(stderr, "resuming the key conversion")
	} else {
		if strings.HasPrefix(resp.Recipient, "age1pq1") {
			fmt.Fprintln(stderr, "the vault already uses a hybrid post-quantum key")
			return nil
		}
		if old.Recipient().String() != resp.Recipient {
			return errors.New("identity does not match the stored recipient")
		}
		if next, err = vault.GenerateIdentity(); err != nil {
			return err
		}
		if wrapped, err = vault.WrapIdentity(next, pw); err != nil {
			return err
		}
	}
	// On a layout 1 server, a crash inside the final swap leaves the challenge
	// encrypted to the new recipient while identity.age still holds the old
	// identity. A layout 2 server swaps both in one transaction.
	if err := c.Login(old); err != nil {
		if err := c.Login(next); err != nil {
			return err
		}
	}
	defer c.Logout()
	if wrapped != nil {
		var r struct {
			Revoked int `json:"revokedDepositKeys"`
		}
		if err := c.Do("POST", "/api/v1/rekey", store.Rekey{Identity: wrapped, Recipient: next.Recipient().String()}, &r); err != nil {
			return err
		}
		if r.Revoked > 0 {
			fmt.Fprintf(stderr, "%d deposit key(s) revoked: they encrypted to the old key; make new ones in the web UI\n", r.Revoked)
		}
	}
	items, blobs, err := reencryptAll(c, old, next)
	if err != nil {
		return err
	}
	if err := c.Do("POST", "/api/v1/rekey/finish", nil, nil); err != nil {
		return err
	}
	agent.Lock(c.Base) // it serves the old identity
	fmt.Fprintf(stderr, "vault converted to a hybrid post-quantum key (%d item(s), %d attachment(s) re-encrypted); run kf unlock again on every device\n", items, blobs)
	return nil
}

// reencryptAll moves every item and attachment the old identity still reads
// to the new key. Files already on the new key are skipped.
func reencryptAll(c *client.Client, old, next vault.Identity) (items, blobs int, err error) {
	var entries []store.Entry
	if err := c.Do("GET", "/api/v1/items", nil, &entries); err != nil {
		return 0, 0, err
	}
	for _, e := range entries {
		ct, err := reencrypt(e.Ciphertext, old, next)
		if err != nil {
			return items, blobs, fmt.Errorf("item %s %w", e.ID, err)
		}
		if ct == nil {
			continue
		}
		if err := c.DoWith("PUT", "/api/v1/items/"+e.ID, http.Header{"If-Match": {e.ETag}}, map[string]any{"ciphertext": ct}, nil); err != nil {
			return items, blobs, err
		}
		items++
	}
	var ids []string
	if err := c.Do("GET", "/api/v1/blobs", nil, &ids); err != nil {
		return items, blobs, err
	}
	for _, id := range ids {
		var data []byte
		if err := c.Do("GET", "/api/v1/blobs/"+id, nil, &data); err != nil {
			return items, blobs, err
		}
		ct, err := reencrypt(data, old, next)
		if err != nil {
			return items, blobs, fmt.Errorf("attachment %s %w", id, err)
		}
		if ct == nil {
			continue
		}
		if err := c.Do("PUT", "/api/v1/blobs/"+id, ct, nil); err != nil {
			return items, blobs, err
		}
		blobs++
	}
	return items, blobs, nil
}

// reencrypt returns ct encrypted to next, or nil when next already reads it.
// The plaintext is kept byte for byte, whatever its format.
func reencrypt(ct []byte, old, next vault.Identity) ([]byte, error) {
	if _, err := vault.Decrypt(ct, next); err == nil {
		return nil, nil
	}
	plain, err := vault.Decrypt(ct, old)
	if err != nil {
		return nil, errors.New("cannot be read with the vault key: delete or restore it, then run kf rekey again")
	}
	out, err := vault.Encrypt(plain, next.Recipient())
	if err != nil {
		return nil, err
	}
	if back, err := vault.Decrypt(out, next); err != nil || !bytes.Equal(back, plain) {
		return nil, errors.New("does not read back after re-encryption")
	}
	return out, nil
}
