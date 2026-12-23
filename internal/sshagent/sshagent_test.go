package sshagent

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"net"
	"path/filepath"
	"sync/atomic"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

// newSigner makes a throwaway key: ed25519, or RSA to cover the SHA-2 flags.
func newSigner(t *testing.T, withRSA bool) ssh.Signer {
	t.Helper()
	var key any
	var err error
	if withRSA {
		key, err = rsa.GenerateKey(rand.Reader, 2048)
	} else {
		_, key, err = ed25519.GenerateKey(rand.Reader)
	}
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return signer
}

// dial serves source on a socket and returns a standard SSH agent client for it.
func dial(t *testing.T, source Source) agent.ExtendedAgent {
	t.Helper()
	l, err := net.Listen("unix", filepath.Join(t.TempDir(), "s"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go Serve(l, New(source))
	c, err := net.Dial("unix", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return agent.NewClient(c)
}

func TestSSHAgentListsAndSignsFromTheSource(t *testing.T) {
	first, second, absent := newSigner(t, false), newSigner(t, true), newSigner(t, false)
	var calls atomic.Int32
	client := dial(t, func() ([]Key, error) {
		calls.Add(1)
		return []Key{{first, "fake-first"}, {second, "fake-second"}}, nil
	})

	keys, err := client.List()
	if err != nil || len(keys) != 2 {
		t.Fatalf("List() = %d key(s), %v, want 2", len(keys), err)
	}
	for i, want := range []Key{{first, "fake-first"}, {second, "fake-second"}} {
		if !bytes.Equal(keys[i].Marshal(), want.Signer.PublicKey().Marshal()) || keys[i].Comment != want.Comment {
			t.Errorf("key %d = %s %q, want the key of %q", i, keys[i].Type(), keys[i].Comment, want.Comment)
		}
	}

	data := []byte("fake data to sign")
	sig, err := client.Sign(first.PublicKey(), data)
	if err != nil {
		t.Fatalf("Sign() = %v", err)
	}
	if err := first.PublicKey().Verify(data, sig); err != nil {
		t.Errorf("the signature does not verify: %v", err)
	}
	// OpenSSH asks an RSA key for SHA-2: the flag must reach the signer.
	sig, err = client.SignWithFlags(second.PublicKey(), data, agent.SignatureFlagRsaSha512)
	if err != nil || sig.Format != ssh.KeyAlgoRSASHA512 {
		t.Fatalf("SignWithFlags(rsa-sha2-512) = %v, %v", sig, err)
	}
	if err := second.PublicKey().Verify(data, sig); err != nil {
		t.Errorf("the RSA signature does not verify: %v", err)
	}
	if _, err := client.Sign(absent.PublicKey(), data); err == nil {
		t.Error("Sign() answered for a key the source does not return")
	}
	// Nothing is kept between two requests: one call of the source each.
	if n := calls.Load(); n != 4 {
		t.Errorf("the source was called %d time(s) for 4 requests", n)
	}
}

func TestSSHAgentWithFailingSourceListsAndSignsNothing(t *testing.T) {
	signer := newSigner(t, false)
	var locked atomic.Bool
	client := dial(t, func() ([]Key, error) {
		if locked.Load() {
			return nil, errors.New("fake: vault locked")
		}
		return []Key{{signer, "fake-key"}}, nil
	})
	if keys, err := client.List(); err != nil || len(keys) != 1 {
		t.Fatalf("List() before the lock = %d key(s), %v", len(keys), err)
	}
	locked.Store(true)
	if keys, err := client.List(); err != nil || len(keys) != 0 {
		t.Errorf("List() after the lock = %d key(s), %v, want none", len(keys), err)
	}
	if _, err := client.Sign(signer.PublicKey(), []byte("fake data")); err == nil {
		t.Error("Sign() answered after the lock")
	}
}

func TestSSHAgentRefusesAddRemoveLockUnlock(t *testing.T) {
	signer := newSigner(t, false)
	client := dial(t, func() ([]Key, error) { return []Key{{signer, "fake-key"}}, nil })
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	for name, request := range map[string]func() error{
		"add":        func() error { return client.Add(agent.AddedKey{PrivateKey: private, Comment: "fake-added"}) },
		"remove":     func() error { return client.Remove(signer.PublicKey()) },
		"remove all": client.RemoveAll,
		"lock":       func() error { return client.Lock([]byte("fake-passphrase")) },
		"unlock":     func() error { return client.Unlock([]byte("fake-passphrase")) },
	} {
		if err := request(); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	// The refused requests changed nothing: the key of the source is still served.
	if keys, err := client.List(); err != nil || len(keys) != 1 || keys[0].Comment != "fake-key" {
		t.Errorf("List() after the refusals = %v, %v", keys, err)
	}
	if _, err := client.Sign(signer.PublicKey(), []byte("fake data")); err != nil {
		t.Errorf("Sign() after the refusals = %v", err)
	}
}
