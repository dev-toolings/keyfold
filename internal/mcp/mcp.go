package mcp

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"keyfold/internal/access"
	"keyfold/internal/agent"
	"keyfold/internal/client"
	"keyfold/internal/vault"
	"keyfold/internal/version"
)

// The MCP operations let an AI agent see what the vault holds, add generated
// secrets, import env files the user declared, store local files and write
// vault values into env files the user declared writable. Whatever an operation
// returns enters the model's conversation, so none ever returns a value or a
// note, and none deletes. kf.pushEnv writes declared env files only.

type listedItem struct {
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	Project     string `json:"project,omitempty"`
	Environment string `json:"environment,omitempty"`
	CreatedAt   string `json:"created_at,omitempty"` // absent from a deposit key's catalog
	UpdatedAt   string `json:"updated_at,omitempty"`
}

type listOutput struct {
	Items []listedItem `json:"items"`
	// CatalogUpdatedAt is set in deposit mode: when the owner's web UI wrote the catalog.
	CatalogUpdatedAt string `json:"catalog_updated_at,omitempty"`
	// Unreadable holds the ids of the items that could not be decrypted, and
	// so are not in Items.
	Unreadable []string `json:"unreadable"`
}

type generateInput struct {
	Name string `json:"name" jsonschema:"name of the new item; must not exist yet"`
	Kind string `json:"kind,omitempty" jsonschema:"login, token or ssh-passphrase; defaults to login"`
}

type generateOutput struct {
	Created string `json:"created"`
	Kind    string `json:"kind"`
	// Pending is set in deposit mode: the item waits for the owner's review.
	Pending bool `json:"pending,omitempty"`
}

// serverHealth is GET /api/v1/health: what the server sees (ciphertext only).
type serverHealth struct {
	API           string `json:"api"`
	Items         int    `json:"items"`
	Blobs         int    `json:"blobs"`
	BlobBytes     int64  `json:"blob_bytes"`
	FreeBytes     uint64 `json:"free_bytes"`
	MaxBlob       int64  `json:"max_blob"`
	TOTP          bool   `json:"totp"`
	Sessions      int    `json:"sessions"`
	UptimeSeconds int64  `json:"uptime_seconds"`
}

type healthOutput struct {
	Server serverHealth `json:"server"`
	// Vault holds the dashboard indicators, by item name.
	Vault vault.Health `json:"vault"`
	// Unreadable holds the ids of the items that could not be decrypted: the
	// indicators leave them out.
	Unreadable []string `json:"unreadable"`
}

// generatedKinds are the kinds a random value makes sense for.
var generatedKinds = []string{"login", "token", "ssh-passphrase"}

// The descriptions are what search returns for each operation.
const (
	listDescription = "List the items of the Keyfold vault: name, kind, optional project and environment, and creation and last modification dates. unreadable: ids of the items that could not be decrypted (damaged file or unknown format), missing from the list. Never returns secret values or notes. The vault must be unlocked first with `kf unlock`."

	healthDescription = "Health check of the Keyfold vault. server: API version, item and attachment counts, attachment bytes, free disk space, TOTP on or off, open sessions, uptime. " +
		"vault: the web dashboard indicators as item names: stale (not modified for more than 90 days), reused (same secret as another item), short (password under 16 characters), weak (estimated under 60 bits), no_totp (website login without a TOTP secret). " +
		"unreadable: ids of the items that could not be decrypted (damaged file or unknown format), left out of the indicators. " +
		"Never returns a value or a note. The vault must be unlocked first with `kf unlock`."

	generateDescription = "Create a new vault item holding a freshly generated random secret. The value is generated and encrypted locally and is never returned: read it later with `kf get <name>` or in the web UI. Fails if the name already exists, or if an item of the vault cannot be decrypted (its name is unknown). The vault must be unlocked first with `kf unlock`."

	importDescription = "Import variables of a remote env file into the vault, as token items named \"<source>.<KEY>\". source is an alias the user declared in ~/.config/keyfold/sources.json (host, absolute path, sudo); the tool cannot read any other host or file. The source can set optional project and environment fields for every new item. Allowed environments are prod, preprod and local. kf reads the file over ssh and encrypts the values locally: the result holds names and a status per key only (imported, unchanged, conflict: the item exists with another value and is left alone, missing: absent or empty in the file). " +
		"Empty keys imports every variable of the file. Never overwrites an item. The vault must be unlocked first with `kf unlock`."
)

func listItems(ctx context.Context, base string) (listOutput, error) {
	c := &client.Client{Base: base, Ctx: ctx}
	_, entries, err := c.Open()
	if err != nil {
		return listOutput{}, err
	}
	defer c.Logout()
	out := listOutput{Items: []listedItem{}, Unreadable: append([]string{}, c.Unreadable...)}
	for _, e := range entries {
		it, _ := vault.Upgrade(e.Item) // the kinds generateItem accepts
		out.Items = append(out.Items, listedItem{
			Name: it.Name, Kind: it.Kind, Project: it.Project, Environment: it.Environment,
			CreatedAt: cmp.Or(it.CreatedAt, it.UpdatedAt), UpdatedAt: it.UpdatedAt,
		})
	}
	slices.SortFunc(out.Items, func(a, b listedItem) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

func vaultHealth(ctx context.Context, base string) (healthOutput, error) {
	c := &client.Client{Base: base, Ctx: ctx}
	_, entries, err := c.Open()
	if err != nil {
		return healthOutput{}, err
	}
	defer c.Logout()
	var out healthOutput
	if err := c.Do("GET", "/api/v1/health", nil, &out.Server); err != nil {
		return healthOutput{}, err
	}
	items := make([]vault.Item, 0, len(entries))
	for _, e := range entries {
		it, _ := vault.Upgrade(e.Item)
		items = append(items, it)
	}
	out.Vault = vault.ComputeHealth(items, time.Now())
	out.Unreadable = append([]string{}, c.Unreadable...)
	return out, nil
}

// checkGenerate returns the name and kind of a generate request, or why it is refused.
func checkGenerate(in generateInput) (string, string, error) {
	name := strings.TrimSpace(in.Name)
	kind := cmp.Or(in.Kind, "login")
	if name == "" {
		return "", "", errors.New("name is empty")
	}
	if !slices.Contains(generatedKinds, kind) {
		return "", "", fmt.Errorf("unknown kind %q (want one of %s)", kind, strings.Join(generatedKinds, ", "))
	}
	return name, kind, nil
}

func generateItem(ctx context.Context, base string, in generateInput) (generateOutput, error) {
	name, kind, err := checkGenerate(in)
	if err != nil {
		return generateOutput{}, err
	}
	c := &client.Client{Base: base, Ctx: ctx}
	id, entries, err := c.Open()
	if err != nil {
		return generateOutput{}, err
	}
	defer c.Logout()
	if _, ok := client.Find(entries, name); ok {
		return generateOutput{}, fmt.Errorf("an item named %q already exists", name)
	}
	if err := c.Whole(); err != nil { // the name may be the one of an item that cannot be read
		return generateOutput{}, err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	it := vault.Item{V: vault.ItemVersion, Name: name, Kind: kind, Value: rand.Text(), CreatedAt: now, UpdatedAt: now}
	if err := c.Put(client.NewEntry(), it, id.Recipient()); err != nil {
		return generateOutput{}, err
	}
	return generateOutput{Created: name, Kind: kind}, nil
}

// Agent sessions expose only send. Vault modes use the local hooks.
type ops struct {
	send       access.Send
	list       func(context.Context) (listOutput, error)
	health     func(context.Context) (healthOutput, error) // nil with a deposit key
	generate   func(context.Context, generateInput) (generateOutput, error)
	importEnv  func(context.Context, importInput) (importOutput, error)
	importFile func(context.Context, fileInput) (generateOutput, error)
	pushEnv    func(context.Context, pushInput) (pushOutput, error) // nil with a deposit key

	listDescription, generateDescription, importDescription, importFileDescription string
	requirement                                                                    string // the last sentence of execute's description
}

// unlockedOps runs the operations with the identity of the unlocked agent.
func unlockedOps(base string) ops {
	return ops{
		list:   func(ctx context.Context) (listOutput, error) { return listItems(ctx, base) },
		health: func(ctx context.Context) (healthOutput, error) { return vaultHealth(ctx, base) },
		generate: func(ctx context.Context, in generateInput) (generateOutput, error) {
			return generateItem(ctx, base, in)
		},
		importEnv:  func(ctx context.Context, in importInput) (importOutput, error) { return importEnv(ctx, base, in) },
		importFile: func(ctx context.Context, in fileInput) (generateOutput, error) { return importFile(ctx, base, in) },
		pushEnv:    func(ctx context.Context, in pushInput) (pushOutput, error) { return pushEnv(ctx, base, in) },

		listDescription: listDescription, generateDescription: generateDescription, importDescription: importDescription,
		importFileDescription: importFileDescription,
		requirement:           "The vault must be unlocked first with `kf unlock`.",
	}
}

// newMCPServer serves search and execute: a script reaches the operations of
// o, whichever identity holds them.
func newMCPServer(o ops) *sdk.Server {
	s := sdk.NewServer(&sdk.Implementation{Name: "keyfold", Version: version.Version}, nil)
	addCodeModeTools(s, o)
	return s
}

// Run serves search and execute over stdin and stdout until the client disconnects.
func Run(c *client.Client, args []string) error {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	restricted := fs.Bool("agent", false, "use only the mounted or current folder session")
	deposit := fs.Bool("deposit", false, "use the deposit key in $KEYFOLD_DEPOSIT_KEY: no unlock, new items wait for the owner's review, no value is ever read")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || (*restricted && *deposit) {
		return errors.New("usage: kf mcp [-deposit | -agent]")
	}
	socket := os.Getenv(access.SocketEnv)
	if socket == "" && c != nil && !*deposit {
		path, err := agent.FolderSocket(c.Base)
		if err != nil {
			return err
		}
		// In agent mode pin the folder even if init has not run yet. Once
		// restricted, this connection can never fall back to vault operations.
		if _, err := os.Lstat(path); *restricted || err == nil {
			socket = path
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	var o ops
	switch {
	case *restricted || socket != "" && !*deposit:
		if socket == "" {
			return fmt.Errorf("%s is required", access.SocketEnv)
		}
		o = agentOps(access.Client(socket))
	case *deposit:
		k, err := depositKeyFromEnv()
		if err != nil {
			return err
		}
		o = depositOps(c.Base, k)
	default:
		o = unlockedOps(c.Base)
	}
	return newMCPServer(o).Run(context.Background(), &sdk.StdioTransport{})
}
