// Command dev-vault seeds, resets or reseeds a local Keyfold development vault
// offline, and sets its master password back to the demo one.
package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"keyfold/internal/store"
	"keyfold/internal/vault"
)

// This is a public fixture value, for local demo data only.
const demoPassword = "keyfold-demo-password"

func main() {
	action := ""
	if len(os.Args) == 2 {
		action = os.Args[1]
	}
	if err := run(action, os.Stdin); err != nil {
		say(os.Stderr, "C_ERR", "%v", err)
		os.Exit(1)
	}
}

// color returns the escape code the Makefile exports under name, or nothing
// outside make: the codes are defined once, in the Makefile.
func color(name string) string {
	return strings.ReplaceAll(os.Getenv(name), `\033`, "\033")
}

func say(w io.Writer, name, format string, args ...any) {
	fmt.Fprintf(w, "%s[make] %s%s\n", color(name), fmt.Sprintf(format, args...), color("C_RESET"))
}

func run(action string, stdin io.Reader) error {
	if action != "seed" && action != "reset" && action != "reseed" && action != "reset-password" {
		return errors.New("usage: dev-vault seed|reset|reseed|reset-password")
	}
	data := os.Getenv("KEYFOLD_DEV_DATA")
	if data == "" {
		return errors.New("DATA must name a local Keyfold data directory")
	}
	dir, err := filepath.Abs(data)
	if err != nil {
		return err
	}
	if action == "reset-password" {
		return resetPassword(dir)
	}
	remove := action != "seed"
	if remove {
		if _, err := os.Lstat(dir); errors.Is(err, os.ErrNotExist) {
			if action == "reset" {
				say(os.Stdout, "C_WARN", "no vault data at %s", dir)
				return nil
			}
			remove = false
		} else if err != nil {
			return err
		}
	}
	st, err := store.OpenOffline(dir)
	group := 0
	if errors.Is(err, store.ErrInUse) {
		if group, err = makeDevGroup(dir); err != nil {
			return fmt.Errorf("%w (%v): stop the keyfold-server that uses %s, then run make %s again", store.ErrInUse, err, dir, action)
		}
		if !remove {
			// Do not stop make dev for a seed that would refuse the vault anyway.
			probe, err := store.Open(dir)
			if err != nil {
				return err
			}
			if err := probe.SeedReady(); err != nil {
				return err
			}
		}
	} else if err != nil {
		return err
	}
	var steps []string
	if group != 0 {
		steps = append(steps, fmt.Sprintf("stop make dev (PID %d)", group))
	}
	if remove {
		steps = append(steps, fmt.Sprintf("permanently delete the vault at %q", dir))
	}
	if len(steps) != 0 {
		if action != "reset" {
			steps = append(steps, "write the demo vault")
		}
		if err := confirm(action, strings.Join(steps, ", then "), stdin); err != nil {
			return err
		}
	}
	if group != 0 {
		say(os.Stdout, "C_WARN", "stopping make dev (PID %d), up to 20 seconds", group)
		if st, err = stopMakeDev(group, dir, action); err != nil {
			return err
		}
	}
	// The lock is held from here to the end: no server can start in between.
	if remove {
		if err := st.Reset(); err != nil {
			return err
		}
		if err := os.Remove(keyFile(dir)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		say(os.Stdout, "C_OK", "vault reset at %s", dir)
	}
	if action != "reset" {
		if err := seed(st); err != nil {
			return err
		}
		if _, err := demoIdentity(st, dir); err != nil {
			return err
		}
		say(os.Stdout, "C_OK", "demo vault created at %s", dir)
		printLogin()
	}
	if group != 0 {
		say(os.Stdout, "C_WARN", "make dev was stopped: run make dev again")
	}
	return nil
}

func printLogin() {
	if email := os.Getenv("KEYFOLD_DEV_EMAIL"); email != "" {
		fmt.Printf("  email     %s%s%s\n", color("C_TARGET"), email, color("C_RESET"))
	}
	fmt.Printf("  password  %s%s%s\n", color("C_TARGET"), demoPassword, color("C_RESET"))
}

// keyFile holds the vault's identity in clear, for reset-password. It sits
// beside the data directory, which accepts no other file.
func keyFile(dir string) string { return dir + ".dev-key" }

// demoIdentity opens the vault with the demo password and keeps its identity
// in keyFile. It returns nil when the vault has another password.
func demoIdentity(st *store.Store, dir string) (vault.Identity, error) {
	wrapped, _, err := st.Identity()
	if err != nil {
		return nil, err
	}
	id, err := vault.UnwrapIdentity(wrapped, demoPassword)
	if err != nil {
		return nil, nil
	}
	return id, os.WriteFile(keyFile(dir), []byte(id.String()+"\n"), 0o600)
}

// resetPassword sets the master password back to the demo one and keeps the
// items. The password encrypts the identity, so this needs the copy in keyFile.
// The server reads the identity on each request: make dev may keep running.
func resetPassword(dir string) error {
	// store.Open would create a missing directory.
	if _, err := os.Stat(dir); err != nil {
		return fmt.Errorf("no vault at %s: run make seed", dir)
	}
	st, err := store.Open(dir)
	if err != nil {
		return err
	}
	defer st.Close()
	_, recipient, err := st.Identity()
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("no vault at %s: run make seed", dir)
	} else if err != nil {
		return err
	}
	id, err := demoIdentity(st, dir)
	if err != nil {
		return err
	}
	if id != nil {
		say(os.Stdout, "C_OK", "the vault at %s already has the demo password", dir)
		printLogin()
		return nil
	}
	saved, err := os.ReadFile(keyFile(dir))
	if err == nil {
		id, err = vault.ParseIdentity(strings.TrimSpace(string(saved)))
	}
	if err != nil || id.Recipient().String() != recipient {
		return fmt.Errorf("%s does not hold the key of this vault, and its password cannot be replaced without it: use the current password, or make reseed to start over (deletes the items)", keyFile(dir))
	}
	wrapped, err := vault.WrapIdentity(id, demoPassword)
	if err != nil {
		return err
	}
	if err := st.SetIdentity(wrapped); err != nil {
		return err
	}
	say(os.Stdout, "C_OK", "master password reset at %s, items kept", dir)
	printLogin()
	return nil
}

// confirm asks before steps are carried out. YES=1 answers for a caller
// without a terminal.
func confirm(action, steps string, stdin io.Reader) error {
	if os.Getenv("KEYFOLD_DEV_YES") == "1" {
		return nil
	}
	fmt.Fprintf(os.Stderr, "%s[make] %s will %s.%s\n[make] Continue? [y/N] ", color("C_WARN"), action, steps, color("C_RESET"))
	input := bufio.NewScanner(stdin)
	if !input.Scan() {
		fmt.Fprintln(os.Stderr)
		return fmt.Errorf("%s canceled, nothing changed: no answer. Run it in a terminal, or add YES=1", action)
	}
	switch answer := strings.ToLower(strings.TrimSpace(input.Text())); answer {
	case "y", "yes", "o", "oui", action:
		return nil
	}
	return fmt.Errorf("%s canceled, nothing changed: answer y to continue", action)
}

// makeDevGroup returns the process group of the make dev whose keyfold-server
// holds the lock of dir, run from the current directory (the repository root,
// where make reset runs). Any other holder is an error: only that make dev,
// which the developer restarts anyway, is stopped. It reads /proc, so Linux only.
func makeDevGroup(dir string) (int, error) {
	var lock unix.Stat_t
	if err := unix.Stat(filepath.Join(dir, ".lock"), &lock); err != nil {
		return 0, err
	}
	locks, err := os.ReadFile("/proc/locks")
	if err != nil {
		return 0, err
	}
	// Lines read "1: FLOCK ADVISORY WRITE <pid> <major>:<minor>:<inode> 0 EOF";
	// a process waiting for the lock has "->" before FLOCK.
	file := fmt.Sprintf("%02x:%02x:%d", unix.Major(uint64(lock.Dev)), unix.Minor(uint64(lock.Dev)), lock.Ino)
	for line := range strings.Lines(string(locks)) {
		fields := strings.Fields(line)
		if len(fields) < 6 || fields[1] != "FLOCK" || fields[5] != file {
			continue
		}
		pid, err := strconv.Atoi(fields[4])
		if err != nil {
			return 0, err
		}
		group, err := unix.Getpgid(pid)
		if err != nil {
			return 0, err
		}
		if group == unix.Getpgrp() {
			return 0, fmt.Errorf("its holder (PID %d) runs in this process group", pid)
		}
		cmdline, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", group))
		if err != nil {
			return 0, err
		}
		args := strings.Split(strings.TrimRight(string(cmdline), "\x00"), "\x00")
		cwd, err := os.Getwd()
		if err != nil {
			return 0, err
		}
		// Getwd may return $PWD through a symlink, /proc gives the real path.
		if cwd, err = filepath.EvalSymlinks(cwd); err != nil {
			return 0, err
		}
		makeDir, err := os.Readlink(fmt.Sprintf("/proc/%d/cwd", group))
		if err != nil {
			return 0, err
		}
		if filepath.Base(args[0]) != "make" || !slices.Contains(args[1:], "dev") || makeDir != cwd {
			return 0, fmt.Errorf("its holder (PID %d) was not started by make dev in %s", pid, cwd)
		}
		return group, nil
	}
	return 0, errors.New("no process holding its lock was found")
}

// stopMakeDev interrupts the make dev process group, as Ctrl-C in its terminal
// does, and returns dir once its keyfold-server has released the lock. The
// server may take up to its 15 second shutdown grace to finish requests.
func stopMakeDev(group int, dir, action string) (*store.Store, error) {
	// The confirmation may have waited: check the holder is still that make dev.
	if again, err := makeDevGroup(dir); err != nil || again != group {
		return nil, fmt.Errorf("make dev (PID %d) no longer holds %s: run make %s again", group, dir, action)
	}
	if err := unix.Kill(-group, unix.SIGINT); err != nil {
		return nil, fmt.Errorf("stop make dev (PID %d): %w", group, err)
	}
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		st, err := store.OpenOffline(dir)
		if !errors.Is(err, store.ErrInUse) {
			return st, err
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("make dev (PID %d) still holds %s after 20 seconds: stop it with Ctrl-C, then run make %s again", group, dir, action)
		}
	}
}

func seed(st *store.Store) error {
	id, err := vault.GenerateIdentity()
	if err != nil {
		return err
	}
	wrapped, err := vault.WrapIdentity(id, demoPassword)
	if err != nil {
		return err
	}

	items := []vault.Item{
		{Name: "Acme Mail", Kind: "login", Folder: "Travail", Favorite: true,
			Username: "demo@example.test", Value: "fake-mail-password", URLs: []string{"https://mail.example.test"}},
		{Name: "Acme API", Kind: "token", Folder: "Travail", Value: "fake-demo-api-token"},
		{Name: "Notes de voyage", Kind: "note", Folder: "Personnel", Note: "Exemple fictif pour la démo."},
		{Name: "Profil de démo", Kind: "identity", Folder: "Personnel",
			Fields: []vault.Field{{Name: "Nom", Value: "Alex Démo"}, {Name: "E-mail", Value: "demo@example.test"}}},
	}
	now := time.Now().UTC().Format(time.RFC3339)
	entries := make([]store.Entry, 0, len(items))
	for index, item := range items {
		item.V = vault.ItemVersion
		item.CreatedAt = now
		item.UpdatedAt = now
		ciphertext, err := vault.EncryptItem(item, id.Recipient())
		if err != nil {
			return err
		}
		entries = append(entries, store.Entry{ID: fmt.Sprintf("%032x", index+1), Ciphertext: ciphertext})
	}
	return st.Seed(wrapped, id.Recipient().String(), entries)
}
