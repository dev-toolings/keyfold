// Command kf is the vault CLI. Secrets only ever go to stdout of a
// non-terminal process (get) or come from stdin (set).
package main

import (
	"bufio"
	"cmp"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"sort"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"

	"keyfold/internal/access"
	"keyfold/internal/agent"
	"keyfold/internal/client"
	"keyfold/internal/mcp"
	"keyfold/internal/vault"
	"keyfold/internal/version"
)

const usage = `usage: kf [-server URL] <command> [args]

commands:
  version                    print the version
  init                       authorize writes to an existing .env or .env.*
                             here, or create a new vault on an empty server
  unlock [-ttl 1h]           unlock and start the background agent for
                             this server (one agent per server URL)
  lock                       stop the unlock agent and folder sessions for this server
  get <name>                 print a value to stdout (refused on a terminal)
  set <name> [-kind K] [-note N]
                             store a value read from stdin (kinds: login,
                             token, note, identity, ssh-key,
                             ssh-passphrase); other fields are kept
  read kf://name/field      print one field (refused on a terminal); fields:
                             value, username, note, url, totp, or a custom
                             field name
  run -env VAR=kf://name/field [-env ...] -- cmd [args]
                             run cmd with secrets in its environment
  inject -i template [-o out]
                             replace {{ kf://name/field }}; out is 0600
  generate [-len 24] [-symbols=false] [-words N]
                             print a random password or EFF passphrase
  totp <name>                print the current TOTP code of an item
  export [-format keyfold|portable|bitwarden-json] [-o file] (-encrypt | -plaintext)
                             export every item; -encrypt asks a passphrase
  import [-preview | -confirm receipt] -format FORMAT <file>
                             keyfold, portable, bitwarden-json, bitwarden-zip,
                             1password-1pux, keepass-xml or csv
                             add the items of an export; one already present
                             is skipped, a taken name gets a " (2)" suffix
  list                       print name, kind, project and environment as tab-separated columns
  verify                     check restored records and attachments, printing only counts
  move [-project P] [-env prod|preprod|local] <name>...
                             file items under a project and an environment,
                             values untouched; -project "" or -env "" clears;
                             a new project is created as in the web UI
  rm <name>                  move an item to trash for 30 days
  trash [list|restore ID|purge ID --confirm]
  offline sync|list|search QUERY|read REF|remove
  family status | invite | accept | revoke | remove | leave | transfer
         accept-transfer | role | group-add | group-remove | grant
         create | put | delete | read (changes require --confirm REVISION)
  migrate [-apply]           rewrite items in the current format (dry run
                             without -apply)
  rekey                      convert the vault to a hybrid post-quantum key
                             (ML-KEM-768 + X25519); run it again to resume
                             after an interruption
  project init               detect variable names and show the Keyfold project link
  project link ITEM KEY      bind an existing local vault item to a detected variable
  project status | unlink KEY
                             list or remove local bindings for this checkout
  project serve              serve a session with the owner approval console
  project run -- cmd [args]  run an isolated command with this project's bindings
  agent serve -profile FILE  serve one restricted session for an isolated client
  agent run -- cmd [args]    use this folder's approval in Linux Bubblewrap
  agent run -profile FILE -- cmd [args]
                             run a Linux command isolated by Bubblewrap
  agent grant ITEM...        allow the agents of this user to use these items
                             without unlock, until ungrant (owner terminal)
  agent grants [-status] | renew ITEM | ungrant ITEM
                             list, check, renew or remove standing grants
  agent exec -env VAR=kf://item/field [-env ...] -- cmd [args]
                             run cmd with granted values, masked in its output
  agent sessions | logs ID | console ID | revoke [ID|--all]
  agent approve ID REQUEST | deny ID REQUEST
                             manage sessions from the owner's terminal
  agent permissions | services | session | invoke NAME
  agent requestAccess NAME | deliver NAME
                             use $KF_AGENT_SOCKET or the current folder's session
  api SERVICE METHOD PATH    call an exact authorized route in this session
  mcp list|status|diff|validate|sync -profile FILE
                             inspect integrations and changes (owner only)
  mcp sync -profile FILE -approve REVISION
                             accept the reviewed catalog after a fresh check
  mcp -agent                 serve only the mounted or current folder session
  mcp [-deposit]             serve search and execute on stdin/stdout, for AI
                             agents: JavaScript calling the operations (list
                             names, generate a secret, import a declared env
                             file; never a value). -deposit works without
                             unlock, with the deposit key in
                             $KEYFOLD_DEPOSIT_KEY: new items wait for review in
                             the web UI
  ssh-agent [-socket PATH]   serve the SSH keys allowed for the agent on a
                             Unix socket and print the SSH_AUTH_SOCK line;
                             keys are read on each request, so kf lock stops it
  ssh-agent -add <name> | -remove <name> | -list
                             allow or refuse an SSH key item for the agent,
                             or list the allowed ones with their fingerprint
  git-credential get|store|erase
                             git credential helper: get answers from the one
                             login or token item whose address matches;
                             store and erase change nothing
  proxy [-listen 127.0.0.1:0] [-- cmd args]
                             forward requests to the upstreams declared in
                             proxy.json, adding the vault credential; a client
                             only holds a throwaway token. With a command,
                             run it with the addresses in its environment

The server URL defaults to $KEYFOLD_SERVER, then http://127.0.0.1:8717.
Only for remote vault creation, set $KEYFOLD_INSTALL_TOKEN to the install token from the server log.
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin, stdout *os.File, stderr io.Writer) int {
	fs := flag.NewFlagSet("kf", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, usage) }
	defaultServer := os.Getenv("KEYFOLD_SERVER")
	if defaultServer == "" {
		defaultServer = "http://127.0.0.1:8717"
	}
	server := fs.String("server", defaultServer, "server URL")
	if err := fs.Parse(args); err != nil || fs.NArg() == 0 {
		fs.Usage()
		return 2
	}
	c := &client.Client{Base: strings.TrimRight(*server, "/")}
	cmd, rest := fs.Arg(0), fs.Args()[1:]

	var err error
	code := 0
	switch cmd {
	case "version":
		fmt.Fprintln(stdout, "kf", version.Display())
		return 0
	case "init":
		if len(rest) != 0 {
			fmt.Fprintln(stderr, "usage: kf init")
			return 2
		}
		err = cmdInit(c, stdin, func(prompt string) (string, error) { return readPassword(stdin, stderr, prompt) }, stderr)
	case "unlock":
		err = cmdUnlock(c, rest, func(prompt string) (string, error) { return readPassword(stdin, stderr, prompt) }, stderr)
	case "project":
		code, err = cmdProject(c, rest, stdin, stdout, stderr)
	case "agent":
		if len(rest) == 1 && rest[0] == "-folder" {
			err = serveFolder(c.Base, stdin, stdout)
		} else if len(rest) > 0 && rest[0] == "grant" {
			err = cmdGrant(c, rest[1:], stdin, func(prompt string) (string, error) { return readPassword(stdin, stderr, prompt) }, stderr)
		} else if len(rest) == 1 && rest[0] == "grants" {
			err = listGrants(c.Base, stdout)
		} else if len(rest) == 2 && rest[0] == "grants" && rest[1] == "-status" {
			err = grantStatus(c, stdout)
		} else if len(rest) == 2 && (rest[0] == "renew" || rest[0] == "ungrant") {
			err = changeGrant(c, rest[0], rest[1], stdin, func(prompt string) (string, error) { return readPassword(stdin, stderr, prompt) }, stderr)
		} else if len(rest) > 0 && rest[0] == "exec" {
			code, err = execGranted(c.Base, rest[1:], stdin, stdout, stderr)
		} else if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
			code, err = cmdBroker(c.Base, rest, stdin, stdout, stderr)
		} else {
			err = cmdAgent(c.Base, rest, stdin, stdout)
		}
	case "api":
		err = cmdAPI(rest, stdout)
	case "lock":
		err = agent.Lock(c.Base)
		if errors.Is(err, agent.ErrNoAgent) {
			err = nil
		}
		err = errors.Join(err, manageBroker(c.Base, "lock", nil, nil, io.Discard))
	case "get":
		// Checked before anything else: no secret may reach a terminal.
		if term.IsTerminal(int(stdout.Fd())) {
			fmt.Fprintln(stderr, "kf: refusing to print a secret to a terminal; pipe or redirect stdout")
			return 1
		}
		err = cmdGet(c, rest, stdout)
	case "read":
		if term.IsTerminal(int(stdout.Fd())) {
			fmt.Fprintln(stderr, "kf: refusing to print a secret to a terminal; pipe or redirect stdout")
			return 1
		}
		err = cmdRead(c, rest, stdout)
	case "run":
		code, err = cmdRun(c, rest, stdin, stdout, stderr)
	case "inject":
		err = cmdInject(c, rest, stdout, stderr)
	case "generate":
		err = cmdGenerate(rest, stdout, stderr)
	case "totp":
		err = cmdTOTP(c, rest, stdout)
	case "export":
		err = cmdExport(c, rest, stdin, stdout, stderr)
	case "import":
		err = cmdImport(c, rest, stdout, stderr)
	case "set":
		err = cmdSet(c, rest, stdin, stderr)
	case "list":
		err = cmdList(c, stdout)
	case "verify":
		return cmdVerify(c, rest, stdout, stderr)
	case "move":
		err = cmdMove(c, rest, stderr)
	case "family":
		err = cmdFamily(c, rest, stdout)
	case "offline":
		err = cmdOffline(c, rest, func(prompt string) (string, error) { return readPassword(stdin, stderr, prompt) }, stdout, stderr)
	case "trash":
		err = cmdTrash(c, rest, stdout)
	case "rm":
		err = cmdRm(c, rest)
	case "migrate":
		err = cmdMigrate(c, rest, stdout, stderr)
	case "rekey":
		err = cmdRekey(c, func(prompt string) (string, error) { return readPassword(stdin, stderr, prompt) }, stderr)
	case "mcp":
		if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
			switch rest[0] {
			case "status", "validate", "diff", "list", "sync":
				err = cmdCatalog(c.Base, rest, stdout, stderr)
			default:
				err = errors.New("unknown mcp command")
			}
		} else {
			err = mcp.Run(c, rest)
		}
	case "ssh-agent":
		err = cmdSSHAgent(c, rest, stdout, stderr)
	case "git-credential":
		code, err = cmdGitCredential(c, rest, stdin, stdout, stderr)
	case "proxy":
		code, err = cmdProxy(c, rest, stdin, stdout, stderr)
	default:
		fs.Usage()
		return 2
	}
	if len(c.Unreadable) > 0 {
		fmt.Fprintf(stderr, "kf: warning: %d item(s) cannot be read and were skipped: %s\n", len(c.Unreadable), strings.Join(c.Unreadable, ", "))
	}
	if err != nil {
		fmt.Fprintln(stderr, "kf:", err)
		return 1
	}
	// A command whose result stands for the whole vault did its work, on a
	// part of it only.
	if len(c.Unreadable) > 0 && (cmd == "list" || cmd == "migrate") {
		return exitPartial
	}
	return code
}

// exitPartial means a command that covers the whole vault found incomplete data.
const exitPartial = 3

// nameArg parses flags placed before or after the single positional name.
func nameArg(fs *flag.FlagSet, args []string) (string, error) {
	if err := fs.Parse(args); err != nil {
		return "", err
	}
	if fs.NArg() == 0 {
		return "", errors.New("missing name")
	}
	name := fs.Arg(0)
	if err := fs.Parse(fs.Args()[1:]); err != nil {
		return "", err
	}
	if fs.NArg() != 0 {
		return "", errors.New("too many arguments")
	}
	return name, nil
}

// readTOTP asks for the TOTP code and drops its spaces. Anything but six digits
// is refused here: an invisible character typed or pasted with the code makes
// net/http reject the header, which reads as an unreachable server.
func readTOTP(password func(string) (string, error)) (string, error) {
	s, err := password("TOTP code: ")
	if err != nil {
		return "", err
	}
	code := strings.Join(strings.Fields(s), "")
	if len(code) != 6 || strings.Trim(code, "0123456789") != "" {
		return "", errors.New("invalid TOTP code: type the 6 digits only (an arrow key or a paste can add invisible characters)")
	}
	return code, nil
}

func cmdInit(c *client.Client, in *os.File, password func(string) (string, error), stderr io.Writer) error {
	if os.Getenv(access.SocketEnv) != "" {
		return errors.New("kf init requires an owner terminal")
	}
	var st struct {
		Initialized bool `json:"initialized"`
		TOTP        bool `json:"totp"`
	}
	if err := c.Do("GET", "/api/v1/status", nil, &st); err != nil {
		return err
	}
	if st.Initialized {
		return initFolder(c, in, password, st.TOTP, stderr)
	}
	pw, err := password("New master password: ")
	if err != nil {
		return err
	}
	if err := vault.CheckMasterPassword(pw); err != nil {
		return err
	}
	again, err := password("Repeat master password: ")
	if err != nil {
		return err
	}
	if pw != again {
		return errors.New("passwords do not match")
	}
	id, err := vault.GenerateIdentity()
	if err != nil {
		return err
	}
	wrapped, err := vault.WrapIdentity(id, pw)
	if err != nil {
		return err
	}
	hdr := http.Header{}
	if token := os.Getenv("KEYFOLD_INSTALL_TOKEN"); token != "" {
		hdr.Set("X-Install-Token", token)
	}
	if err := c.DoWith("POST", "/api/v1/init", hdr, map[string]any{"identity": wrapped, "recipient": id.Recipient().String()}, nil); err != nil {
		return err
	}
	fmt.Fprintln(stderr, "vault initialized")
	return nil
}

func unlockIdentity(c *client.Client, password func(string) (string, error), totp bool) (vault.Identity, error) {
	pw, err := password("Master password: ")
	if err != nil {
		return nil, err
	}
	if totp {
		if c.TOTP, err = readTOTP(password); err != nil {
			return nil, err
		}
	}
	var resp struct {
		Identity  []byte `json:"identity"`
		Recipient string `json:"recipient"`
	}
	err = c.Do("GET", "/api/v1/identity", nil, &resp)
	c.TOTP = "" // single use
	if err != nil {
		return nil, err
	}
	id, err := vault.UnwrapIdentity(resp.Identity, pw)
	if err != nil {
		return nil, err
	}
	if id.Recipient().String() != resp.Recipient {
		return nil, errors.New("identity does not match the stored recipient")
	}
	return id, nil
}

func cmdUnlock(c *client.Client, args []string, password func(string) (string, error), stderr io.Writer) error {
	fs := flag.NewFlagSet("unlock", flag.ContinueOnError)
	fs.SetOutput(stderr)
	ttl := fs.Duration("ttl", time.Hour, "agent lifetime")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *ttl <= 0 {
		return errors.New("ttl must be positive")
	}
	var st struct {
		TOTP bool `json:"totp"`
	}
	if err := c.Do("GET", "/api/v1/status", nil, &st); err != nil {
		return err
	}
	id, err := unlockIdentity(c, password, st.TOTP)
	if err != nil {
		return err
	}
	agent.Lock(c.Base) // replace a previous agent for this server, if any

	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, "-server", c.Base, "agent", "-ttl", ttl.String())
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	fmt.Fprintln(in, id.String())
	in.Close()
	line, err := bufio.NewReader(out).ReadString('\n')
	if line = strings.TrimSpace(line); err != nil || line != "ready" {
		cmd.Process.Kill()
		cmd.Wait()
		if line != "" {
			return fmt.Errorf("agent failed to start: %s", line)
		}
		return errors.New("agent failed to start")
	}
	cmd.Process.Release()
	fmt.Fprintf(stderr, "unlocked for %s\n", ttl)
	return nil
}

// cmdAgent is the detached process started by unlock, serving the agent for
// server. It reads the identity from stdin, never from argv or the environment.
func cmdAgent(server string, args []string, stdin, stdout *os.File) error {
	fs := flag.NewFlagSet("agent", flag.ContinueOnError)
	ttl := fs.Duration("ttl", time.Hour, "agent lifetime")
	if err := fs.Parse(args); err != nil {
		return err
	}
	b, err := io.ReadAll(io.LimitReader(stdin, 4096))
	if err != nil {
		return err
	}
	id, err := vault.ParseIdentity(strings.TrimSpace(string(b)))
	if err != nil {
		return errors.New("agent: invalid identity on stdin")
	}
	l, err := agent.Listen(server)
	if err != nil {
		fmt.Fprintln(stdout, err) // unlock shows it: the agent has no terminal
		return err
	}
	fmt.Fprintln(stdout, "ready")
	stdout.Close()
	agent.Serve(l, id.String(), *ttl)
	return nil
}

func cmdGet(c *client.Client, args []string, stdout io.Writer) error {
	if len(args) != 1 {
		return errors.New("usage: kf get <name>")
	}
	_, entries, err := c.Open()
	if err != nil {
		return err
	}
	defer c.Logout()
	e, ok := client.Find(entries, args[0])
	if !ok {
		return fmt.Errorf("no item named %q", args[0])
	}
	_, err = fmt.Fprintln(stdout, e.Item.Value)
	return err
}

func cmdSet(c *client.Client, args []string, stdin *os.File, stderr io.Writer) error {
	fs := flag.NewFlagSet("set", flag.ContinueOnError)
	fs.SetOutput(stderr)
	kind := fs.String("kind", "", "item kind (default: unchanged, login for a new item)")
	note := fs.String("note", "", "note (default: unchanged)")
	name, err := nameArg(fs, args)
	if err != nil {
		return err
	}
	if *kind != "" && !slices.Contains(vault.Kinds, *kind) {
		return fmt.Errorf("unknown kind %q (want one of %s)", *kind, strings.Join(vault.Kinds, ", "))
	}
	var value string
	if term.IsTerminal(int(stdin.Fd())) {
		value, err = readPassword(stdin, stderr, "Value: ")
		if err != nil {
			return err
		}
	} else {
		b, err := io.ReadAll(io.LimitReader(stdin, 512<<10))
		if err != nil {
			return err
		}
		value = strings.TrimSuffix(strings.TrimSuffix(string(b), "\n"), "\r")
	}
	if value == "" {
		return errors.New("empty value")
	}

	id, entries, err := c.Open()
	if err != nil {
		return err
	}
	defer c.Logout()
	// An existing item keeps every field the flags do not set: the web UI
	// may have added a username, URLs or custom fields.
	now := time.Now().UTC().Format(time.RFC3339)
	e, ok := client.Find(entries, name)
	if ok {
		e.Item, _ = vault.Upgrade(e.Item)
		e.Item.CreatedAt = cmp.Or(e.Item.CreatedAt, e.Item.UpdatedAt)
	} else {
		if err := c.Whole(); err != nil { // the name may be the one of an item that cannot be read
			return err
		}
		e = client.NewEntry()
		e.Item = vault.Item{V: vault.ItemVersion, Name: name, Kind: "login", CreatedAt: now}
	}
	it := vault.WithValue(e.Item, value, now)
	it.UpdatedAt = now
	if *kind != "" {
		it.Kind = *kind
	}
	// An SSH key also gets its key pair, the form kf ssh-agent serves and
	// the web UI shows. The consent given with ssh-agent -add stays. A value
	// that is not a private key is stored as before.
	if it.Kind == "ssh-key" {
		if key, err := mcp.SSHKeyOf(value + "\n"); err == nil {
			key.Agent = it.SSHKey != nil && it.SSHKey.Agent
			it.SSHKey = key
		}
	}
	setFlags := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { setFlags[f.Name] = true })
	if setFlags["note"] {
		it.Note = *note
	}
	return c.Put(e, it, id.Recipient())
}

// cmdMigrate rewrites items stored in an older format. Without -apply it only
// reports what it would change. Each write is conditional on the version read.
func cmdMigrate(c *client.Client, args []string, stdout io.Writer, stderr io.Writer) error {
	fs := flag.NewFlagSet("migrate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	apply := fs.Bool("apply", false, "write the migrated items")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("usage: kf migrate [-apply]")
	}
	id, entries, err := c.Open()
	if err != nil {
		return err
	}
	defer c.Logout()
	sort.Slice(entries, func(i, j int) bool { return entries[i].Item.Name < entries[j].Item.Name })
	n := 0
	for _, e := range entries {
		it, changed := vault.Upgrade(e.Item)
		if !changed {
			continue
		}
		n++
		fmt.Fprintf(stdout, "%s\tv%d %s -> v%d %s\n", e.Item.Name, max(e.Item.V, 1), e.Item.Kind, it.V, it.Kind)
		if *apply {
			if err := c.Put(e, it, id.Recipient()); err != nil {
				return fmt.Errorf("%s: %w", e.Item.Name, err)
			}
		}
	}
	switch {
	case n == 0:
		fmt.Fprintln(stderr, "every item is already in the current format")
	case *apply:
		fmt.Fprintf(stderr, "%d item(s) migrated\n", n)
	default:
		fmt.Fprintf(stderr, "%d item(s) to migrate; run again with -apply to write them\n", n)
	}
	return nil
}

func cmdList(c *client.Client, stdout io.Writer) error {
	_, entries, err := c.Open()
	if err != nil {
		return err
	}
	defer c.Logout()
	sort.Slice(entries, func(i, j int) bool { return entries[i].Item.Name < entries[j].Item.Name })
	for _, e := range entries {
		it, _ := vault.Upgrade(e.Item) // same kinds as the web UI and `set -kind`
		fmt.Fprintf(stdout, "%s\t%s\t%s\t%s\n", it.Name, it.Kind, it.Project, it.Environment)
	}
	return nil
}

// cmdMove sets the project and the environment of items, nothing else. Every
// name is checked before the first write, so a typo moves nothing.
func cmdMove(c *client.Client, args []string, stderr io.Writer) error {
	fs := flag.NewFlagSet("move", flag.ContinueOnError)
	fs.SetOutput(stderr)
	project := fs.String("project", "", "project name (\"\" clears it)")
	env := fs.String("env", "", "environment: "+strings.Join(vault.Environments, ", ")+" (\"\" clears it)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	if fs.NArg() == 0 || len(set) == 0 {
		return errors.New("usage: kf move [-project P] [-env E] <name>...")
	}
	if err := vault.CheckEnvironment(*env); err != nil {
		return err
	}
	id, entries, err := c.Open()
	if err != nil {
		return err
	}
	defer c.Logout()
	targets := make([]client.Entry, 0, fs.NArg())
	seen := make(map[string]bool, fs.NArg())
	for _, name := range fs.Args() {
		e, ok := client.Find(entries, name)
		if !ok {
			return fmt.Errorf("no item named %q", name)
		}
		if seen[e.ID] {
			continue
		}
		seen[e.ID] = true
		targets = append(targets, e)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	name := strings.TrimSpace(*project)
	if set["project"] && name != "" {
		key := vault.ProjectNameKey(name)
		i := slices.IndexFunc(c.Projects, func(p vault.Item) bool { return p.NameKey == key })
		if i >= 0 {
			name = c.Projects[i].Name // items carry the project's own spelling
		} else {
			p := vault.Item{V: vault.ProjectVersion, Kind: vault.ProjectKind, Name: name, NameKey: key, CreatedAt: now, UpdatedAt: now}
			if err := c.Put(client.NewEntry(), p, id.Recipient()); err != nil {
				return fmt.Errorf("create project %q: %w", name, err)
			}
			fmt.Fprintf(stderr, "project %q created\n", name)
		}
	}
	for moved, e := range targets {
		it, _ := vault.Upgrade(e.Item)
		if set["project"] {
			it.Project = name
		}
		if set["env"] {
			it.Environment = *env
		}
		it.UpdatedAt = now
		if err := c.Put(e, it, id.Recipient()); err != nil {
			return fmt.Errorf("%q: %w (%d of %d item(s) moved before failure)", e.Item.Name, err, moved, len(targets))
		}
	}
	return nil
}

func cmdRm(c *client.Client, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: kf rm <name>")
	}
	_, entries, err := c.Open()
	if err != nil {
		return err
	}
	defer c.Logout()
	e, ok := client.Find(entries, args[0])
	if !ok {
		return fmt.Errorf("no item named %q", args[0])
	}
	return c.DoWith("POST", "/api/v1/items/"+e.ID+"/trash", http.Header{"If-Match": {e.ETag}}, nil, nil)
}
