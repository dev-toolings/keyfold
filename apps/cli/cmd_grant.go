package main

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"

	"keyfold/internal/access"
	"keyfold/internal/agent"
	"keyfold/internal/catalog"
	"keyfold/internal/client"
	"keyfold/internal/vault"
)

// A standing grant lets the agents of this user account use chosen vault items
// without kf unlock, until the owner removes it. The items are copied out of
// the vault, sealed by systemd-creds for this user on this machine. That keeps
// them unreadable in a backup or on another machine. It does not isolate them
// from a program of the same user.
type standingGrant struct {
	Server  string    `json:"server"`
	Item    string    `json:"item"`
	Granted time.Time `json:"granted"`
	Sealed  []byte    `json:"sealed"`
}

const grantUsage = "usage: kf agent grant ITEM [ITEM...] | grants [-status] | renew ITEM | ungrant ITEM"

var sealCommand = "/usr/bin/systemd-creds"

func grantName(server, item string) string {
	return catalog.Digest([2]string{server, item})[:32]
}

func sealGrant(name string, data []byte, action string) ([]byte, error) {
	cmd := exec.Command(sealCommand, action, "--user", "--name=kf-"+name, "-", "-")
	cmd.Stdin = bytes.NewReader(data)
	out, err := cmd.Output()
	if err != nil {
		return nil, errors.New("systemd-creds could not " + action + " the grant (systemd 256 or later is required)")
	}
	return out, nil
}

func readGrants(server string) ([]standingGrant, error) {
	dir, err := agent.GrantDir(false)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return nil, err
	}
	var grants []standingGrant
	for _, path := range files {
		info, err := os.Lstat(path)
		if err != nil {
			return nil, err
		}
		if st, ok := info.Sys().(*syscall.Stat_t); !ok || int(st.Uid) != os.Getuid() || info.Mode() != 0600 {
			return nil, fmt.Errorf("%s is not a private file of this user", path)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var g standingGrant
		if json.Unmarshal(data, &g) != nil || filepath.Base(path) != grantName(g.Server, g.Item)+".json" {
			return nil, fmt.Errorf("invalid grant file %s", path)
		}
		if g.Server == server {
			grants = append(grants, g)
		}
	}
	return grants, nil
}

func writeGrant(server string, item vault.Item, now time.Time) error {
	dir, err := agent.GrantDir(true)
	if err != nil {
		return err
	}
	// References read these fields only. Former values, attachments and
	// passkeys stay in the vault.
	data, err := json.Marshal(vault.Item{
		Name: item.Name, Kind: item.Kind, Value: item.Value, Note: item.Note,
		Username: item.Username, URLs: item.URLs, TOTP: item.TOTP, Fields: item.Fields,
	})
	if err != nil {
		return err
	}
	name := grantName(server, item.Name)
	sealed, err := sealGrant(name, data, "encrypt")
	if err != nil {
		return err
	}
	data, err = json.Marshal(standingGrant{Server: server, Item: item.Name, Granted: now.UTC(), Sealed: sealed})
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".grant-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if err := errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, name+".json"))
}

// cmdGrant always asks for the master password, even when the vault is already
// unlocked: an agent with a terminal must not extend its own access.
func cmdGrant(c *client.Client, args []string, in *os.File, password func(string) (string, error), out io.Writer) error {
	return authorizeGrant(c, "grant", args, in, password, out)
}

func authorizeGrant(c *client.Client, action string, args []string, in *os.File, password func(string) (string, error), out io.Writer) error {
	if os.Getenv(access.SocketEnv) != "" {
		return errors.New("kf agent grant requires an owner terminal")
	}
	if len(args) == 0 || slices.ContainsFunc(args, func(s string) bool { return s == "" || strings.HasPrefix(s, "-") }) {
		return errors.New(grantUsage)
	}
	terminal, ok := out.(*os.File)
	if in == nil || !term.IsTerminal(int(in.Fd())) || !ok || !term.IsTerminal(int(terminal.Fd())) {
		return errors.New("run kf agent grant in a trusted owner terminal")
	}
	var st struct {
		TOTP bool `json:"totp"`
	}
	if err := c.Do("GET", "/api/v1/status", nil, &st); err != nil {
		return err
	}
	fmt.Fprintf(out, "Keyfold %q\n", c.Base)
	id, err := unlockIdentity(c, password, st.TOTP)
	if err != nil {
		return err
	}
	entries, err := c.OpenOnce(id)
	if err != nil {
		return err
	}
	c.Logout()
	if action == "ungrant" {
		fmt.Fprintf(out, "Remove local access to %+q? [y/N] ", args[0])
		if !grantConsent(in) {
			return errors.New("cancelled, nothing removed")
		}
		return ungrant(c.Base, args[0])
	}
	if err := c.Whole(); err != nil {
		return err
	}
	var items []vault.Item
	for _, name := range args {
		e, ok := client.Find(entries, name)
		if !ok {
			return fmt.Errorf("no item named %q", name)
		}
		if action == "renew" {
			grants, err := readGrants(c.Base)
			if err != nil {
				return err
			}
			index := slices.IndexFunc(grants, func(g standingGrant) bool { return g.Item == name })
			if index < 0 {
				return errors.New("no standing grant to renew")
			}
			old, err := readSealedItem(grants[index])
			if err != nil {
				return err
			}
			e.Item = renewFields(old, e.Item)
		}
		items = append(items, e.Item)
	}
	fmt.Fprintln(out, "Every program of your user account, agents included, can then use:")
	for _, item := range items {
		fmt.Fprintf(out, "  %+q\n", item.Name)
	}
	fmt.Fprint(out, "Without unlock, across restarts, until kf agent ungrant. Allow? [y/N] ")
	if !grantConsent(in) {
		return errors.New("cancelled, nothing granted")
	}
	for _, item := range items {
		if err := writeGrant(c.Base, item, time.Now()); err != nil {
			return err
		}
	}
	fmt.Fprintln(out, "Granted. Agents run: kf agent exec -env VAR=kf://ITEM/FIELD -- command")
	fmt.Fprintln(out, "After a change, check kf agent grants -status and run kf agent renew ITEM.")
	return nil
}

func grantConsent(in *os.File) bool {
	answer := bufio.NewScanner(in)
	return answer.Scan() && slices.Contains([]string{"y", "yes", "o", "oui"}, strings.ToLower(strings.TrimSpace(answer.Text())))
}
func listGrants(server string, out io.Writer) error {
	grants, err := readGrants(server)
	if err != nil {
		return err
	}
	type public struct {
		Item    string    `json:"item"`
		Granted time.Time `json:"granted"`
	}
	list := []public{}
	for _, g := range grants {
		list = append(list, public{g.Item, g.Granted})
	}
	return json.NewEncoder(out).Encode(list)
}

func ungrant(server, item string) error {
	dir, err := agent.GrantDir(false)
	if err == nil {
		err = os.Remove(filepath.Join(dir, grantName(server, item)+".json"))
	}
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("no grant for %q", item)
	}
	return err
}

// execGranted runs a command of the agent's choice with granted values in its
// environment. The output is masked so a value never lands in a transcript by
// accident. A command can still send it elsewhere: grant items accordingly.
func execGranted(server string, args []string, stdin io.Reader, stdout, stderr io.Writer) (int, error) {
	fs := flag.NewFlagSet("agent exec", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var envs envFlags
	fs.Var(&envs, "env", "VAR=kf://item/field, repeatable")
	if err := fs.Parse(args); err != nil {
		return 2, err
	}
	if fs.NArg() == 0 || len(envs) == 0 {
		return 2, errors.New("usage: kf agent exec -env VAR=kf://item/field [-env ...] -- command [args]")
	}
	grants, err := readGrants(server)
	if err != nil {
		return 1, err
	}
	env := os.Environ()
	var secrets []string
	for _, e := range envs {
		key, ref, ok := strings.Cut(e, "=")
		if !ok || key == "" {
			return 2, fmt.Errorf("-env %q: want VAR=kf://item/field", e)
		}
		name, field, err := client.ParseRef(ref)
		if err != nil {
			return 2, err
		}
		i := slices.IndexFunc(grants, func(g standingGrant) bool { return g.Item == name })
		if i < 0 {
			return 1, fmt.Errorf("%q is not granted: the owner runs kf agent grant %q once", name, name)
		}
		data, err := sealGrant(grantName(server, name), grants[i].Sealed, "decrypt")
		if err != nil {
			return 1, err
		}
		var item vault.Item
		if err := json.Unmarshal(data, &item); err != nil {
			return 1, errors.New("invalid grant content")
		}
		value, err := client.Resolve([]client.Entry{{Item: item}}, ref, time.Now())
		if err != nil {
			return 1, err
		}
		if value == "" {
			return 1, fmt.Errorf("%s is empty", ref)
		}
		env = append(env, key+"="+value)
		if field != "username" && field != "url" {
			secrets = append(secrets, value)
		}
	}
	cmd := exec.Command(fs.Arg(0), fs.Args()[1:]...)
	cmd.Env, cmd.Stdin = env, stdin
	o, e := newMask(stdout, secrets), newMask(stderr, secrets)
	cmd.Stdout, cmd.Stderr = o, e
	err = cmd.Run()
	err = errors.Join(err, o.Flush(), e.Flush())
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode(), nil
	}
	return 0, err
}

// mask replaces the secrets in a stream, also when a write splits one.
type mask struct {
	w       io.Writer
	secrets [][]byte
	keep    int
	buf     []byte
}

func newMask(w io.Writer, values []string) *mask {
	m := &mask{w: w}
	add := func(s string) {
		if s != "" && !slices.ContainsFunc(m.secrets, func(b []byte) bool { return string(b) == s }) {
			m.secrets = append(m.secrets, []byte(s))
			m.keep = max(m.keep, len(s)-1)
		}
	}
	for _, v := range values {
		quoted, _ := json.Marshal(v)
		add(v)
		add(strings.Trim(string(quoted), `"`))
		add(url.QueryEscape(v))
		add(url.PathEscape(v))
		add(base64.StdEncoding.EncodeToString([]byte(v)))
		add(base64.RawURLEncoding.EncodeToString([]byte(v)))
		// A tool often prints a multi-line key line by line.
		for line := range strings.Lines(v) {
			if line = strings.TrimSpace(line); len(line) >= 8 {
				add(line)
			}
		}
	}
	// Longest first, so a shorter form never leaves part of a longer one.
	slices.SortFunc(m.secrets, func(a, b []byte) int { return len(b) - len(a) })
	return m
}

func (m *mask) replace() {
	for _, s := range m.secrets {
		m.buf = bytes.ReplaceAll(m.buf, s, []byte("[keyfold]"))
	}
}

func (m *mask) Write(p []byte) (int, error) {
	m.buf = append(m.buf, p...)
	m.replace()
	if n := len(m.buf) - m.keep; n > 0 {
		if _, err := m.w.Write(m.buf[:n]); err != nil {
			return 0, err
		}
		m.buf = append(m.buf[:0], m.buf[n:]...)
	}
	return len(p), nil
}

func (m *mask) Flush() error {
	_, err := m.w.Write(m.buf)
	m.buf = nil
	return err
}
