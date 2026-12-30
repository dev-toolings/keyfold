package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"keyfold/internal/store"
	"keyfold/internal/vault"
)

func TestSeedCreatesReadableDemoVault(t *testing.T) {
	st, err := store.OpenOffline(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := seed(st); err != nil {
		t.Fatal(err)
	}
	wrapped, recipient, err := st.Identity()
	if err != nil {
		t.Fatal(err)
	}
	id, err := vault.UnwrapIdentity(wrapped, demoPassword)
	if err != nil {
		t.Fatal(err)
	}
	if id.Recipient().String() != recipient {
		t.Fatal("seed identity does not match its recipient")
	}
	if err := seed(st); err == nil {
		t.Fatal("seed replaced an initialized vault")
	}
	entries, err := st.Items()
	if err != nil {
		t.Fatal(err)
	}
	kinds := make(map[string]bool)
	for _, entry := range entries {
		item, err := vault.DecryptItem(entry.Ciphertext, id)
		if err != nil {
			t.Fatal(err)
		}
		kinds[item.Kind] = true
	}
	for _, kind := range []string{"login", "token", "note", "identity"} {
		if !kinds[kind] {
			t.Errorf("missing demo item of kind %s", kind)
		}
	}
}

// TestMain lets a test run the tool as its own process, as make does: the
// vault lock is only released when the process ends.
func TestMain(m *testing.M) {
	if action := os.Getenv("KEYFOLD_DEV_TEST_ACTION"); action != "" {
		os.Args = []string{"dev-vault", action}
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestReseedConfirmation(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("KEYFOLD_DEV_DATA", dir)
	t.Setenv("KEYFOLD_DEV_YES", "")
	run := func(action, answer string) error {
		cmd := exec.Command(os.Args[0])
		cmd.Env = append(os.Environ(), "KEYFOLD_DEV_TEST_ACTION="+action)
		cmd.Stdin = strings.NewReader(answer)
		return cmd.Run()
	}
	recipient := func() string {
		t.Helper()
		st, err := store.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		_, recipient, err := st.Identity()
		if err != nil {
			t.Fatal(err)
		}
		return recipient
	}
	if err := run("seed", ""); err != nil {
		t.Fatal(err)
	}
	for _, answer := range []string{"", "\n", "n\n", "reset\n"} {
		before := recipient()
		if err := run("reseed", answer); err == nil {
			t.Errorf("answer %q was accepted", answer)
		}
		if recipient() != before {
			t.Errorf("answer %q replaced the vault", answer)
		}
	}
	for _, answer := range []string{"y\n", "oui\n", "reseed\n", "YES \n"} {
		before := recipient()
		if err := run("reseed", answer); err != nil {
			t.Errorf("answer %q: %v", answer, err)
		}
		if recipient() == before {
			t.Errorf("answer %q kept the old vault", answer)
		}
	}
	t.Setenv("KEYFOLD_DEV_YES", "1")
	before := recipient()
	if err := run("reseed", ""); err != nil {
		t.Fatal(err)
	}
	if recipient() == before {
		t.Error("YES=1 kept the old vault")
	}
}

func TestResetPasswordKeepsItems(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	if err := resetPassword(dir); err == nil {
		t.Fatal("a missing vault was accepted")
	}
	st, err := store.OpenOffline(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := seed(st); err != nil {
		t.Fatal(err)
	}
	id, err := demoIdentity(st, dir)
	if err != nil || id == nil {
		t.Fatalf("demo identity: %v, %v", id, err)
	}
	if info, err := os.Stat(keyFile(dir)); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("key file: %v, %v", info, err)
	}
	forget := func() {
		t.Helper()
		wrapped, err := vault.WrapIdentity(id, "a forgotten password")
		if err != nil {
			t.Fatal(err)
		}
		if err := st.SetIdentity(wrapped); err != nil {
			t.Fatal(err)
		}
	}

	// st still holds the vault, as make dev does.
	forget()
	if err := resetPassword(dir); err != nil {
		t.Fatal(err)
	}
	wrapped, _, err := st.Identity()
	if err != nil {
		t.Fatal(err)
	}
	again, err := vault.UnwrapIdentity(wrapped, demoPassword)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := st.Items()
	if err != nil || len(entries) == 0 {
		t.Fatalf("entries: %d, %v", len(entries), err)
	}
	for _, entry := range entries {
		if _, err := vault.DecryptItem(entry.Ciphertext, again); err != nil {
			t.Fatal(err)
		}
	}

	// The key of another vault must not replace this one's.
	forget()
	other, err := vault.GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyFile(dir), []byte(other.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := resetPassword(dir); err == nil {
		t.Fatal("the key of another vault was accepted")
	}
}

// holdLock waits until the flock of dir is free, starts args in their own
// process group, as a shell starts a job, and returns once they hold it.
func holdLock(t *testing.T, dir string, args ...string) *exec.Cmd {
	t.Helper()
	f, err := os.Open(filepath.Join(dir, ".lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	// locked reports whether another process holds the lock.
	locked := func() bool {
		err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
		if err == nil {
			unix.Flock(int(f.Fd()), unix.LOCK_UN)
		}
		return errors.Is(err, unix.EWOULDBLOCK)
	}
	for deadline := time.Now().Add(5 * time.Second); locked(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("a previous holder never released the lock")
		}
	}
	cmd := exec.Command(args[0], args[1:]...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cmd.ProcessState == nil { // a reaped group id may already be reused
			unix.Kill(-cmd.Process.Pid, unix.SIGKILL)
			cmd.Wait()
		}
	})
	for deadline := time.Now().Add(5 * time.Second); !locked(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the lock holder never took the lock")
		}
	}
	return cmd
}

func TestStopsOnlyMakeDev(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("make dev is found through /proc, on Linux only")
	}
	for _, tool := range []string{"make", "flock", "sleep"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " is not installed")
		}
	}
	dir := t.TempDir()
	if _, err := store.Open(dir); err != nil {
		t.Fatal(err)
	}
	lock := filepath.Join(dir, ".lock")
	if err := os.WriteFile(lock, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	other := holdLock(t, dir, "flock", lock, "sleep", "60")
	if _, err := makeDevGroup(dir); err == nil {
		t.Fatal("a lock holder not started by make dev would be stopped")
	}
	unix.Kill(-other.Process.Pid, unix.SIGKILL)
	other.Wait()

	makefile := filepath.Join(t.TempDir(), "Makefile")
	if err := os.WriteFile(makefile, []byte("dev:\n\tflock "+lock+" sleep 60\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	elsewhere := holdLock(t, dir, "make", "-C", t.TempDir(), "-f", makefile, "dev")
	if _, err := makeDevGroup(dir); err == nil {
		t.Fatal("a make dev run from another directory would be stopped")
	}
	unix.Kill(-elsewhere.Process.Pid, unix.SIGKILL)
	elsewhere.Wait()

	dev := holdLock(t, dir, "make", "-f", makefile, "dev")
	group, err := makeDevGroup(dir)
	if err != nil {
		t.Fatal(err)
	}
	if group != dev.Process.Pid {
		t.Fatalf("found process group %d, make dev is %d", group, dev.Process.Pid)
	}
	st, err := stopMakeDev(group, dir, "reset")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Reset(); err != nil {
		t.Fatal(err)
	}
	if err := dev.Wait(); err == nil {
		t.Fatal("make dev exited normally instead of being interrupted")
	}
}
