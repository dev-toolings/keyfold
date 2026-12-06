package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"keyfold/internal/client"
	"keyfold/internal/vault"
)

// importFile stores a local file as one vault item: a login password, a
// note, an identity, an SSH key or passphrase, a token. The agent names the
// file; kf reads and encrypts it itself, so the content never passes through
// the model, and no result holds it.

type fileInput struct {
	Path        string        `json:"path" jsonschema:"local file to store: an absolute path or one starting with ~/"`
	Name        string        `json:"name" jsonschema:"name of the item; must not exist yet, unless replace is set"`
	Kind        string        `json:"kind" jsonschema:"login, token, note, identity, ssh-key or ssh-passphrase"`
	Username    string        `json:"username,omitempty" jsonschema:"username of a login"`
	URLs        []string      `json:"urls,omitempty" jsonschema:"addresses, such as ssh://user@host:port for each server an SSH key opens"`
	Fields      []vault.Field `json:"fields,omitempty" jsonschema:"custom fields shown as written, such as the ssh config alias of a server; hidden: true masks one"`
	Project     string        `json:"project,omitempty"`
	Environment string        `json:"environment,omitempty" jsonschema:"prod, preprod or local"`
	Replace     bool          `json:"replace,omitempty" jsonschema:"deposit key only: propose a new version of an existing item, which the owner accepts or refuses"`
}

// maxFileSize matches what `kf set` reads from stdin.
const maxFileSize = 512 << 10

const fileKinds = "urls and fields are stored as given. login, token, ssh-passphrase: the file is the secret, a final newline dropped. note: the file is the note text. identity: KEY=value lines (env file syntax), one field each. ssh-key: an OpenSSH or PEM private key, encrypted or not; kf adds its public key and SHA256 fingerprint."

const (
	importFileDescription = "Create a vault item from a local file of this machine. " + fileKinds + " " +
		"kf reads the file and encrypts it locally: the result holds the name and kind only, never the content. Fails if the name already exists, or if an item of the vault cannot be decrypted (its name is unknown). The vault must be unlocked first with `kf unlock`."

	depositImportFileDescription = "Deposit a vault item made from a local file of this machine. " + fileKinds + " " +
		"kf reads the file and encrypts it locally for the vault: the result holds the name and kind only; this key cannot read it back. Fails if the catalog lists the name, unless replace is true: the deposit then waits for the owner's choice (replace, keep both, refuse). A second deposit of the same item is not repeated. " +
		"The item waits for review: once the owner opens the vault in the web UI, a new name is added, a name already taken waits for the owner's choice. Works without unlocking the vault."
)

// fileItem reads in.Path and returns the item it becomes.
func fileItem(in fileInput, now string) (vault.Item, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return vault.Item{}, errors.New("name is empty")
	}
	if !slices.Contains(vault.Kinds, in.Kind) {
		return vault.Item{}, fmt.Errorf("unknown kind %q (want one of %s)", in.Kind, strings.Join(vault.Kinds, ", "))
	}
	if err := vault.CheckEnvironment(in.Environment); err != nil {
		return vault.Item{}, err
	}
	content, err := readLocalFile(in.Path)
	if err != nil {
		return vault.Item{}, err
	}
	it := vault.Item{V: vault.ItemVersion, Name: name, Kind: in.Kind, Project: strings.TrimSpace(in.Project),
		Environment: in.Environment, URLs: in.URLs, Fields: in.Fields, CreatedAt: now, UpdatedAt: now}
	if in.Kind == "login" {
		it.Username = in.Username
	}
	switch in.Kind {
	case "ssh-key":
		it.SSHKey, err = sshKeyOf(content)
		if err != nil {
			return vault.Item{}, fmt.Errorf("%s: %w", in.Path, err)
		}
	case "identity":
		order, values := parseEnv([]byte(content))
		for _, k := range order {
			if values[k] != "" {
				it.Fields = append(it.Fields, vault.Field{Name: k, Value: values[k]})
			}
		}
		if len(it.Fields) == 0 {
			return vault.Item{}, fmt.Errorf("%s holds no KEY=value line", in.Path)
		}
	default:
		it.Value = strings.TrimSuffix(strings.TrimSuffix(content, "\n"), "\r")
		if it.Value == "" {
			return vault.Item{}, fmt.Errorf("%s is empty", in.Path)
		}
	}
	return it, nil
}

// readLocalFile reads a regular file of at most maxFileSize bytes. Errors
// name the path only: a message never quotes the content.
func readLocalFile(path string) (string, error) {
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		path = filepath.Join(home, rest)
	}
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("path %q is not absolute: start it with / or ~/", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !fi.Mode().IsRegular() {
		return "", fmt.Errorf("%s is not a regular file", path)
	}
	if fi.Size() > maxFileSize {
		return "", fmt.Errorf("%s is %d bytes, over %d KiB", path, fi.Size(), maxFileSize>>10)
	}
	b, err := io.ReadAll(io.LimitReader(f, maxFileSize))
	return string(b), err
}

// sshKeyOf returns the key pair of a private key file. An encrypted key
// keeps its encryption: its public key is read from the file all the same.
func sshKeyOf(private string) (*vault.SSHKey, error) {
	var pub ssh.PublicKey
	signer, err := ssh.ParsePrivateKey([]byte(private))
	var missing *ssh.PassphraseMissingError
	switch {
	case err == nil:
		pub = signer.PublicKey()
	case errors.As(err, &missing) && missing.PublicKey != nil:
		pub = missing.PublicKey
	default:
		return nil, errors.New("not an SSH private key, or an encrypted one whose public key the file does not hold")
	}
	return &vault.SSHKey{
		Private:     private,
		Public:      strings.TrimSuffix(string(ssh.MarshalAuthorizedKey(pub)), "\n"),
		Fingerprint: ssh.FingerprintSHA256(pub),
	}, nil
}

func importFile(ctx context.Context, base string, in fileInput) (generateOutput, error) {
	if in.Replace {
		return generateOutput{}, errors.New("replace works with a deposit key only (kf mcp -deposit): the owner reviews the new version")
	}
	it, err := fileItem(in, time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		return generateOutput{}, err
	}
	c := &client.Client{Base: base, Ctx: ctx}
	id, entries, err := c.Open()
	if err != nil {
		return generateOutput{}, err
	}
	defer c.Logout()
	if _, ok := client.Find(entries, it.Name); ok {
		return generateOutput{}, fmt.Errorf("an item named %q already exists", it.Name)
	}
	if err := c.Whole(); err != nil { // the name may be the one of an item that cannot be read
		return generateOutput{}, err
	}
	if err := c.Put(client.NewEntry(), it, id.Recipient()); err != nil {
		return generateOutput{}, err
	}
	return generateOutput{Created: it.Name, Kind: it.Kind}, nil
}

func (k depositKey) importFile(ctx context.Context, base string, in fileInput) (generateOutput, error) {
	it, err := fileItem(in, time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		return generateOutput{}, err
	}
	c := k.client(ctx, base)
	if items, _, err := k.catalog(c); err == nil && !in.Replace {
		for _, listed := range items {
			if listed.Name == it.Name {
				return generateOutput{}, fmt.Errorf("an item named %q already exists", it.Name)
			}
		}
	}
	// The id covers the whole item but its dates: the same file deposited
	// again with other addresses or fields is a new deposit.
	stamped := it
	stamped.CreatedAt, stamped.UpdatedAt = "", ""
	content, err := json.Marshal(stamped)
	if err != nil {
		return generateOutput{}, err
	}
	if _, err := k.deposit(c, k.depositID(it.Name, string(content)), it); err != nil {
		return generateOutput{}, err
	}
	return generateOutput{Created: it.Name, Kind: it.Kind, Pending: true}, nil
}
