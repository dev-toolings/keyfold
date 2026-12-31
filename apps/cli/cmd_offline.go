package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"filippo.io/age"
	"golang.org/x/term"

	"keyfold/internal/client"
	"keyfold/internal/vault"
)

const offlineLifetime = 30 * 24 * time.Hour

type offlineSnapshot struct {
	Server string
	Synced time.Time
	Items  []vault.Item
}

func cmdOffline(c *client.Client, args []string, password func(string) (string, error), stdout *os.File, stderr io.Writer) error {
	usage := errors.New("usage: kf offline sync|list|search QUERY|read REF|remove")
	if len(args) == 0 {
		return usage
	}
	action := args[0]
	switch action {
	case "read", "search":
		if len(args) != 2 || args[1] == "" {
			return usage
		}
		if action == "read" {
			if term.IsTerminal(int(stdout.Fd())) {
				return errors.New("refusing to print a secret to a terminal; pipe or redirect stdout")
			}
			if _, _, err := client.ParseRef(args[1]); err != nil {
				return usage
			}
		}
	case "sync", "list", "remove":
		if len(args) != 1 {
			return usage
		}
	default:
		return usage
	}
	path, err := offlinePath(c.Base, action == "sync")
	if errors.Is(err, os.ErrNotExist) && action == "remove" {
		return nil
	}
	if err != nil {
		return err
	}
	if action == "remove" {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	if action == "sync" {
		var status struct {
			TOTP bool `json:"totp"`
		}
		if err := c.Do("GET", "/api/v1/status", nil, &status); err != nil {
			return err
		}
		// Never reuse an agent or persist its identity. Enrollment requires the
		// same owner authentication as a new interactive unlock.
		var pw string
		id, err := unlockIdentity(c, func(prompt string) (string, error) {
			answer, err := password(prompt)
			if pw == "" {
				pw = answer
			}
			return answer, err
		}, status.TOTP)
		if err != nil {
			return err
		}
		entries, err := c.OpenOnce(id)
		if err != nil {
			return err
		}
		defer c.Logout()
		if err := c.Whole(); err != nil {
			return errors.New("incomplete vault, offline copy not refreshed")
		}
		snapshot := offlineSnapshot{Server: c.Base, Synced: time.Now().UTC()}
		for _, e := range entries {
			it := e.Item
			if it.Archived {
				continue
			}
			// Only the fields resolved by kf read. Exclude history, passkeys, SSH
			// private keys, attachments, session state and the vault identity.
			snapshot.Items = append(snapshot.Items, vault.Item{Name: it.Name, Value: it.Value, Note: it.Note, Username: it.Username, URLs: it.URLs, TOTP: it.TOTP, Fields: it.Fields})
		}
		if err := snapshot.save(path, pw); err != nil {
			return err
		}
		_, err = fmt.Fprintf(stderr, "Offline copy refreshed (%d items). Expires %s.\n", len(snapshot.Items), snapshot.Synced.Add(offlineLifetime).Format(time.RFC3339))
		return err
	}
	pw, err := password("Master password: ")
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	snapshot, err := loadOffline(path, c.Base, pw, now)
	if err != nil {
		return err
	}
	fmt.Fprintf(stderr, "Offline copy synced %s (%s ago).\n", snapshot.Synced.Format(time.RFC3339), now.Sub(snapshot.Synced).Round(time.Second))
	var entries []client.Entry
	for _, item := range snapshot.Items {
		if action == "read" {
			entries = append(entries, client.Entry{Item: item})
			continue
		}
		if action == "search" && !strings.Contains(strings.ToLower(item.Name), strings.ToLower(args[1])) {
			continue
		}
		if _, err := fmt.Fprintf(stdout, "%q\n", item.Name); err != nil {
			return err
		}
	}
	if action == "read" {
		value, err := client.Resolve(entries, args[1], now)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(stdout, value)
		return err
	}
	return nil
}

func offlinePath(server string, create bool) (string, error) {
	config, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(config, "keyfold", "offline")
	if create {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return "", err
		}
	}
	for _, part := range []string{filepath.Dir(dir), dir} {
		info, err := os.Lstat(part)
		if err != nil {
			return "", err
		}
		st, ok := info.Sys().(*syscall.Stat_t)
		if !ok || int(st.Uid) != os.Getuid() || !info.IsDir() || info.Mode().Perm()&0022 != 0 || part == dir && info.Mode().Perm() != 0700 {
			return "", errors.New("unsafe offline directory, use a private user configuration folder")
		}
	}
	return filepath.Join(dir, fmt.Sprintf("%x.age", sha256.Sum256([]byte(server)))), nil
}

func (snapshot offlineSnapshot) save(path, password string) error {
	data, err := json.Marshal(snapshot)
	if err != nil {
		return err
	}
	recipient, err := age.NewScryptRecipient(password)
	if err != nil {
		return err
	}
	recipient.SetWorkFactor(vault.ScryptWorkFactor)
	sealed, err := vault.Encrypt(data, recipient)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".sync-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(sealed); err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func loadOffline(path, server, password string, now time.Time) (offlineSnapshot, error) {
	var empty offlineSnapshot
	info, err := os.Lstat(path)
	if err != nil {
		return empty, err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int(st.Uid) != os.Getuid() || info.Mode() != 0600 || st.Nlink != 1 {
		return empty, errors.New("unsafe offline snapshot")
	}
	f, err := os.Open(path)
	if err != nil {
		return empty, err
	}
	defer f.Close()
	if current, err := f.Stat(); err != nil || !os.SameFile(info, current) {
		return empty, errors.New("offline snapshot changed, try again")
	}
	id, err := age.NewScryptIdentity(password)
	if err != nil {
		return empty, err
	}
	id.SetMaxWorkFactor(vault.ScryptWorkFactor)
	r, err := age.Decrypt(f, id)
	if err != nil {
		return empty, errors.New("wrong master password or damaged offline copy")
	}
	data, err := io.ReadAll(r)
	var snapshot offlineSnapshot
	if err != nil || json.Unmarshal(data, &snapshot) != nil || snapshot.Server != server {
		return empty, errors.New("invalid offline copy")
	}
	if now.Before(snapshot.Synced) || now.Sub(snapshot.Synced) >= offlineLifetime {
		return empty, errors.New("offline copy expired or clock changed, run kf offline sync")
	}
	return snapshot, nil
}
