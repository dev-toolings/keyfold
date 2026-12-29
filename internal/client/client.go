// Package client talks to the vault server API for the Go clients (kf and its
// MCP server): HTTP calls, the challenge login, and the decrypted items.
package client

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"keyfold/internal/agent"
	"keyfold/internal/hosts"
	"keyfold/internal/store"
	"keyfold/internal/vault"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"

	"filippo.io/age"
)

// httpClient bounds every call, so a silent server fails the command instead
// of hanging it. It never follows a redirect: the API sends none, and one to
// another scheme or host would carry the session token there.
var httpClient = &http.Client{
	Timeout:       30 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// Client talks to the server API.
type Client struct {
	Base  string
	Ctx   context.Context // bounds the HTTP calls; nil: the client timeout only
	Token string
	// Deposit is the token of a Deposit key (kf mcp -Deposit): it reaches the inbox only.
	Deposit string
	TOTP    string // sent once with the identity download when the server asks for it
	// Unreadable holds the ids of the items open could not decrypt: a damaged
	// file, or a format this kf does not know. They are skipped, not fatal.
	Unreadable []string
	Projects   []vault.Item
}

type responseError struct {
	statusCode int
	message    string
}

func (e *responseError) Error() string { return e.message }

func (c *Client) Do(method, path string, in, out any) error {
	return c.DoWith(method, path, nil, in, out)
}

// DoWith is do with extra request headers.
func (c *Client) DoWith(method, path string, hdr http.Header, in, out any) error {
	// A []byte in and a *[]byte out travel raw: the attachments.
	var body io.Reader
	raw, isRaw := in.([]byte)
	if isRaw {
		body = bytes.NewReader(raw)
	} else if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	// Tokens and the TOTP code travel in headers: never in clear
	// over a network. Checked here, so commands that stay local (lock, the
	// agent) run whatever the server URL is.
	if u, err := url.Parse(c.Base); err != nil || (u.Scheme != "https" && (u.Scheme != "http" || !hosts.Loopback(hosts.Name(u.Host)))) {
		return fmt.Errorf("server %s: use an https:// URL, plain http is only accepted for a loopback address", c.Base)
	}
	req, err := http.NewRequestWithContext(cmp.Or(c.Ctx, context.Background()), method, c.Base+path, body)
	if err != nil {
		return err
	}
	for k, v := range hdr {
		req.Header[k] = v
	}
	if isRaw {
		req.Header.Set("Content-Type", "application/octet-stream")
	} else if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	if c.Deposit != "" {
		req.Header.Set("Authorization", "Deposit "+c.Deposit)
	}
	if c.TOTP != "" {
		req.Header.Set("X-TOTP-Code", c.TOTP)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		var certErr *tls.CertificateVerificationError
		if errors.As(err, &certErr) {
			var unknownAuthority x509.UnknownAuthorityError
			if errors.As(certErr.Err, &unknownAuthority) {
				return fmt.Errorf("the server at %s presents a certificate this machine does not trust (%v)", c.Base, certErr.Err)
			}
			return fmt.Errorf("certificate verification failed for the server at %s (%v): check the server certificate and hostname", c.Base, certErr.Err)
		}

		// Transport errors can include the request URL or raw response text.
		var reason string
		var dnsErr *net.DNSError
		var errno syscall.Errno
		switch {
		case errors.Is(err, context.Canceled):
			reason = context.Canceled.Error()
		case errors.Is(err, context.DeadlineExceeded):
			reason = "request timed out"
		case errors.As(err, &dnsErr):
			reason = "DNS lookup failed"
		case errors.As(err, &errno):
			reason = errno.Error()
		}
		if reason != "" {
			return fmt.Errorf("server unreachable at %s: %s", c.Base, reason)
		}
		return fmt.Errorf("server unreachable at %s", c.Base)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		var e struct {
			Error string `json:"error"`
		}
		json.NewDecoder(resp.Body).Decode(&e)
		return &responseError{resp.StatusCode, fmt.Sprintf("server: %s %s: %d %s", method, path, resp.StatusCode, e.Error)}
	}
	switch out := out.(type) {
	case *[]byte:
		*out, err = io.ReadAll(resp.Body)
		return err
	case func(io.Reader) error:
		return out(resp.Body)
	case nil:
		return nil
	default:
		return json.NewDecoder(resp.Body).Decode(out)
	}
}

// Login proves possession of the identity and stores the session token.
func (c *Client) Login(id age.Identity) error {
	var ch struct {
		ID         string `json:"id"`
		Ciphertext []byte `json:"ciphertext"`
	}
	if err := c.Do("POST", "/api/v1/challenge", nil, &ch); err != nil {
		return err
	}
	answer, err := vault.Decrypt(ch.Ciphertext, id)
	if err != nil {
		return errors.New("cannot decrypt the server challenge: the agent identity does not match this vault")
	}
	var s struct {
		Token string `json:"token"`
	}
	// Under a deadline (MCP), the session request ignores it: cut midway, it
	// would leave a session whose token nobody holds. Its own 10 s bound keeps
	// the deadline close. The CLI has no deadline and keeps the HTTP timeout.
	saved := c.Ctx
	if saved != nil {
		var cancel context.CancelFunc
		c.Ctx, cancel = context.WithTimeout(context.WithoutCancel(saved), 10*time.Second)
		defer cancel()
	}
	err = c.Do("POST", "/api/v1/session", map[string]any{"id": ch.ID, "answer": answer}, &s)
	c.Ctx = saved
	if err != nil {
		return err
	}
	c.Token = s.Token
	return nil
}

// Logout closes the session even when c.ctx is done, so a script that ran out
// of time leaves no open session behind; under a deadline it waits 5 s at
// most. The CLI has no deadline and keeps the HTTP timeout.
func (c *Client) Logout() {
	if c.Ctx != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		c.Ctx = ctx
	}
	c.Do("POST", "/api/v1/lock", nil, nil)
}

type Entry struct {
	ID   string
	ETag string // empty for an item not stored yet
	Item vault.Item
}

// Put encrypts it in the current format and stores it under e.id. An entry
// read from the server is written only if nobody changed it meanwhile.
func (c *Client) Put(e Entry, it vault.Item, r age.Recipient) error {
	ct, err := vault.EncryptItem(it, r)
	if err != nil {
		return err
	}
	var hdr http.Header
	if e.ETag != "" {
		hdr = http.Header{"If-Match": {e.ETag}}
	}
	return c.DoWith("PUT", "/api/v1/items/"+e.ID, hdr, map[string]any{"ciphertext": ct}, nil)
}

// NewEntry returns an entry with a fresh random id.
func NewEntry() Entry {
	b := make([]byte, 16)
	rand.Read(b)
	return Entry{ID: hex.EncodeToString(b)}
}

func (c *Client) loginWithAgent() (vault.Identity, error) {
	s, err := agent.Identity(c.Base)
	if err != nil {
		return nil, err
	}
	id, err := vault.ParseIdentity(s)
	if err != nil {
		return nil, errors.New("agent returned an invalid identity")
	}
	if err := c.Login(id); err != nil {
		return nil, err
	}
	return id, nil
}

// Open logs in with the agent identity and decrypts every item it can. One
// item that cannot be read must not put every other secret out of reach: its
// id goes to c.unreadable.
func (c *Client) Open() (vault.Identity, []Entry, error) {
	id, err := c.loginWithAgent()
	if err != nil {
		return nil, nil, err
	}
	entries, err := c.readEntries(id)
	if err != nil {
		return nil, nil, err
	}
	return id, entries, nil
}

// OpenOnce authenticates in this process only, without an unlock socket.
// The caller must log out after reading the entries.
func (c *Client) OpenOnce(id vault.Identity) ([]Entry, error) {
	if err := c.Login(id); err != nil {
		return nil, err
	}
	return c.readEntries(id)
}

func (c *Client) readEntries(id vault.Identity) ([]Entry, error) {
	var raw []store.Entry
	if err := c.Do("GET", "/api/v1/items", nil, &raw); err != nil {
		c.Logout()
		return nil, err
	}
	entries := make([]Entry, 0, len(raw))
	c.Projects = nil
	for _, r := range raw {
		it, err := vault.DecryptItem(r.Ciphertext, id)
		if err != nil {
			c.Unreadable = append(c.Unreadable, r.ID)
			continue
		}
		if it.Kind == vault.ProjectKind {
			c.Projects = append(c.Projects, it)
			continue
		}
		entries = append(entries, Entry{ID: r.ID, ETag: r.ETag, Item: it})
	}
	return entries, nil
}

// Whole returns an error when open skipped items. Their names are unknown, so
// a command that takes a name for free could make a second item of that name,
// and one that writes the vault to a file would leave them out.
func (c *Client) Whole() error {
	if len(c.Unreadable) == 0 {
		return nil
	}
	// The ids are in the error itself: an MCP caller sees nothing else.
	return fmt.Errorf("this needs the whole vault, and %d item(s) cannot be read (%s): upgrade kf if a newer Keyfold wrote them, else restore them from a backup; deleting them by id (DELETE /api/v1/items/<id>) removes them for good",
		len(c.Unreadable), strings.Join(c.Unreadable, ", "))
}

func Find(entries []Entry, name string) (Entry, bool) {
	for _, e := range entries {
		if e.Item.Name == name {
			return e, true
		}
	}
	return Entry{}, false
}
