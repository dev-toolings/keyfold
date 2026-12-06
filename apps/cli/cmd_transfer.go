package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"filippo.io/age"
	"golang.org/x/term"

	"keyfold/internal/client"
	"keyfold/internal/transfer"
	"keyfold/internal/vault"
)

const ageMagic = "age-encryption.org/v1\n"

// cmdExport writes every item, decrypted, in a format another manager reads.
// It must be told -encrypt (age with a passphrase) or -plaintext, and never
// writes to a terminal.
func cmdExport(c *client.Client, args []string, stdin, stdout *os.File, stderr io.Writer) error {
	fs := flag.NewFlagSet("export", flag.ContinueOnError)
	fs.SetOutput(stderr)
	format := fs.String("format", "keyfold", "keyfold or bitwarden-json")
	out := fs.String("o", "", "output file, created 0600 (default: stdout)")
	encrypt := fs.Bool("encrypt", false, "encrypt the export with a passphrase (asked on the terminal)")
	plaintext := fs.Bool("plaintext", false, "write the secrets in clear")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *encrypt == *plaintext {
		return errors.New("usage: kf export [-format keyfold|bitwarden-json] [-o file] (-encrypt | -plaintext)")
	}
	if *out == "" && term.IsTerminal(int(stdout.Fd())) {
		return errors.New("refusing to write an export to a terminal; use -o or redirect stdout")
	}
	var r age.Recipient
	if *encrypt {
		pw, err := readPassword(stdin, stderr, "Export passphrase: ")
		if err != nil {
			return err
		}
		if err := vault.CheckMasterPassword(pw); err != nil {
			return errors.New(strings.Replace(err.Error(), "master password", "export passphrase", 1))
		}
		if again, err := readPassword(stdin, stderr, "Repeat passphrase: "); err != nil || again != pw {
			return errors.New("passphrases do not match")
		}
		sr, err := age.NewScryptRecipient(pw)
		if err != nil {
			return err
		}
		sr.SetWorkFactor(vault.ScryptWorkFactor)
		r = sr
	}
	_, entries, err := c.Open()
	if err != nil {
		return err
	}
	defer c.Logout()
	if err := c.Whole(); err != nil { // never a file that passes for the whole vault
		return err
	}
	items := make([]vault.Item, 0, len(entries))
	attached := 0
	for _, e := range entries {
		it, _ := vault.Upgrade(e.Item)
		items = append(items, it)
		attached += len(it.Attachments)
	}
	if *format == "keyfold" {
		items = append(items, c.Projects...)
	} else if len(c.Projects) > 0 {
		fmt.Fprintf(stderr, "warning: %d project(s) require the Keyfold export format\n", len(c.Projects))
	}
	if attached > 0 {
		fmt.Fprintf(stderr, "warning: %d attachment(s) are not exported; download them from the web UI\n", attached)
	}
	slices.SortFunc(items, func(a, b vault.Item) int { return strings.Compare(a.Name, b.Name) })
	data, err := transfer.Export(*format, items)
	if err != nil {
		return err
	}
	if r != nil {
		if data, err = vault.Encrypt(data, r); err != nil {
			return err
		}
	}
	if *out == "" {
		_, err = stdout.Write(data)
	} else {
		err = writePrivate(*out, data)
	}
	if err == nil {
		fmt.Fprintf(stderr, "%d item(s) exported\n", len(items))
	}
	return err
}

// cmdImport adds the items of an export file. An identical import is skipped;
// another name clash gets a " (2)" suffix.
// An age file (from `export -encrypt`) asks for its passphrase.
func cmdImport(c *client.Client, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("import", flag.ContinueOnError)
	fs.SetOutput(stderr)
	format := fs.String("format", "", strings.Join(transfer.Formats, ", "))
	file, err := nameArg(fs, args)
	if err != nil || *format == "" {
		return errors.New("usage: kf import -format " + strings.Join(transfer.Formats, "|") + " <file>")
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	if bytes.HasPrefix(data, []byte(ageMagic)) {
		pw, err := readPassword(os.Stdin, stderr, "Export passphrase: ")
		if err != nil {
			return err
		}
		sid, err := age.NewScryptIdentity(pw)
		if err != nil {
			return err
		}
		if data, err = vault.Decrypt(data, sid); err != nil {
			return errors.New("wrong passphrase or damaged export")
		}
	}
	items, skipped, err := transfer.Import(*format, data, time.Now())
	if err != nil {
		return err
	}
	id, entries, err := c.Open()
	if err != nil {
		return err
	}
	defer c.Logout()
	if err := c.Whole(); err != nil { // an imported item may be one that cannot be read
		return err
	}
	items, projectDuplicates, err := prepareProjectImports(items, c.Projects)
	if err != nil {
		return err
	}
	byName := make(map[string]vault.Item, len(entries)+len(items))
	for _, e := range entries {
		byName[e.Item.Name] = e.Item
	}
	compareClassification := *format == "keyfold"
	added, dups := 0, projectDuplicates
	for _, it := range items {
		if it.Kind == vault.ProjectKind {
			if err := c.Put(client.NewEntry(), it, id.Recipient()); err != nil {
				return fmt.Errorf("%s: %w (%d item(s) imported before)", it.Name, err, added)
			}
			added++
			continue
		}
		// Walk "name", "name (2)"... to find a previous import or a free name.
		name, dup := it.Name, false
		for n := 2; ; n++ {
			previous, ok := byName[name]
			if !ok {
				break
			}
			if sameImport(previous, it, compareClassification) {
				dup = true
				break
			}
			name = fmt.Sprintf("%s (%d)", it.Name, n)
		}
		if dup {
			dups++
			continue
		}
		it.Name = name
		if err := c.Put(client.NewEntry(), it, id.Recipient()); err != nil {
			return fmt.Errorf("%s: %w (%d item(s) imported before)", it.Name, err, added)
		}
		byName[it.Name] = it
		added++
	}
	for _, name := range skipped {
		fmt.Fprintf(stdout, "skipped\t%s\n", name)
	}
	fmt.Fprintf(stderr, "%d item(s) imported, %d already present, %d of an unsupported type (payment cards...)\n", added, dups, len(skipped))
	return nil
}

// Project memberships use the name. Keep an existing project or reject a
// metadata conflict before any writes, so a suffix cannot detach its items.
func prepareProjectImports(items, existing []vault.Item) ([]vault.Item, int, error) {
	projects := make(map[string]vault.Item, len(existing))
	for _, project := range existing {
		projects[project.NameKey] = project
	}
	kept := make([]vault.Item, 0, len(items))
	duplicates := 0
	for _, item := range items {
		if item.Kind == vault.ProjectKind {
			if previous, ok := projects[item.NameKey]; ok {
				if !sameImport(previous, item, true) {
					return nil, 0, fmt.Errorf("project %q already exists with different classification", item.Name)
				}
				duplicates++
				continue
			}
			projects[item.NameKey] = item
		}
		kept = append(kept, item)
	}
	return kept, duplicates, nil
}

func sameImport(a, b vault.Item, compareClassification bool) bool {
	if (compareClassification || b.Environment != "") && a.Environment != b.Environment {
		return false
	}
	return sameness(a) == sameness(b) && (!compareClassification ||
		a.Project == b.Project && a.Specialty == b.Specialty &&
			slices.Equal(a.Languages, b.Languages) && slices.Equal(a.Tags, b.Tags))
}

// sameness tells two copies of one item apart from two items sharing a name.
func sameness(it vault.Item) string {
	key := it.Value + "\x00" + it.Username + "\x00" + it.Note
	if it.SSHKey != nil {
		key += "\x00" + it.SSHKey.Private
	}
	return key
}
