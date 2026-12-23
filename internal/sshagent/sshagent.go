// Package sshagent serves the SSH agent protocol over keys it does not hold:
// each request asks a source for the keys allowed at that moment, so a vault
// locked between two requests stops the agent with no restart.
package sshagent

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"net"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

// Key is one key the agent may serve. Comment is what a client sees next to it.
type Key struct {
	Signer  ssh.Signer
	Comment string
}

// Source returns the keys allowed right now. It is called on every list and
// sign request, from several connections at once.
type Source func() ([]Key, error)

// errRefused answers every request that would change the keys or lock the
// agent: the vault is the only source of keys, and kf lock the only lock.
var errRefused = errors.New("sshagent: refused, the keys come from the vault only")

type vaultAgent struct{ source Source }

// New returns an agent that lists and signs with the keys of source and
// refuses add, remove, lock and unlock.
func New(source Source) agent.ExtendedAgent { return vaultAgent{source} }

// List returns no key when the source fails, as a locked agent does.
func (a vaultAgent) List() ([]*agent.Key, error) {
	keys, err := a.source()
	if err != nil {
		return nil, nil
	}
	list := make([]*agent.Key, 0, len(keys))
	for _, k := range keys {
		pub := k.Signer.PublicKey()
		list = append(list, &agent.Key{Format: pub.Type(), Blob: pub.Marshal(), Comment: k.Comment})
	}
	return list, nil
}

func (a vaultAgent) Sign(key ssh.PublicKey, data []byte) (*ssh.Signature, error) {
	return a.SignWithFlags(key, data, 0)
}

func (a vaultAgent) SignWithFlags(key ssh.PublicKey, data []byte, flags agent.SignatureFlags) (*ssh.Signature, error) {
	keys, err := a.source()
	if err != nil {
		return nil, err
	}
	wanted := key.Marshal()
	for _, k := range keys {
		if !bytes.Equal(k.Signer.PublicKey().Marshal(), wanted) {
			continue
		}
		if flags == 0 {
			return k.Signer.Sign(rand.Reader, data)
		}
		// An RSA key signs with SHA-2 only when the client asks for it.
		var algorithm string
		switch flags {
		case agent.SignatureFlagRsaSha256:
			algorithm = ssh.KeyAlgoRSASHA256
		case agent.SignatureFlagRsaSha512:
			algorithm = ssh.KeyAlgoRSASHA512
		default:
			return nil, fmt.Errorf("sshagent: unsupported signature flags: %d", flags)
		}
		signer, ok := k.Signer.(ssh.AlgorithmSigner)
		if !ok {
			return nil, fmt.Errorf("sshagent: this key cannot sign with %s", algorithm)
		}
		return signer.SignWithAlgorithm(rand.Reader, data, algorithm)
	}
	return nil, errors.New("sshagent: no such key")
}

func (a vaultAgent) Signers() ([]ssh.Signer, error) {
	keys, err := a.source()
	if err != nil {
		return nil, err
	}
	signers := make([]ssh.Signer, 0, len(keys))
	for _, k := range keys {
		signers = append(signers, k.Signer)
	}
	return signers, nil
}

func (vaultAgent) Add(agent.AddedKey) error   { return errRefused }
func (vaultAgent) Remove(ssh.PublicKey) error { return errRefused }
func (vaultAgent) RemoveAll() error           { return errRefused }
func (vaultAgent) Lock([]byte) error          { return errRefused }
func (vaultAgent) Unlock([]byte) error        { return errRefused }

func (vaultAgent) Extension(string, []byte) ([]byte, error) {
	return nil, agent.ErrExtensionUnsupported
}

// Serve answers the SSH agent protocol on each connection of l until l stops
// accepting, and returns that error. A connection that is still open then
// keeps being served until its client closes it or the process exits.
func Serve(l net.Listener, a agent.Agent) error {
	for {
		c, err := l.Accept()
		if err != nil {
			return err
		}
		go func() {
			defer c.Close()
			agent.ServeAgent(a, c)
		}()
	}
}
