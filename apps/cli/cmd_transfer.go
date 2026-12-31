package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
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
	format := fs.String("format", "keyfold", "keyfold, portable or bitwarden-json")
	out := fs.String("o", "", "output file, created 0600 (default: stdout)")
	encrypt := fs.Bool("encrypt", false, "encrypt the export with a passphrase (asked on the terminal)")
	plaintext := fs.Bool("plaintext", false, "write the secrets in clear")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *encrypt == *plaintext {
		return errors.New("usage: kf export [-format keyfold|portable|bitwarden-json] [-o file] (-encrypt | -plaintext)")
	}
	if *format == "portable" && !*encrypt {
		return errors.New("portable archives require -encrypt")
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
	id, entries, err := c.Open()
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
	if *format == "keyfold" || *format == "portable" {
		items = append(items, c.Projects...)
	} else if len(c.Projects) > 0 {
		fmt.Fprintf(stderr, "warning: %d project(s) require the Keyfold export format\n", len(c.Projects))
	}
	if attached > 0 && *format != "portable" {
		fmt.Fprintf(stderr, "warning: %d attachment(s) are not exported; download them from the web UI\n", attached)
	}
	slices.SortFunc(items, func(a, b vault.Item) int { return strings.Compare(a.Name, b.Name) })
	var data []byte
	if *format == "portable" {
		data, err = exportPortable(c, id, items)
	} else {
		data, err = transfer.Export(*format, items)
	}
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
	preview := fs.Bool("preview", false, "report conversion losses without importing")
	confirm := fs.String("confirm", "", "apply the matching preview")
	file, err := nameArg(fs, args)
	if err != nil || *format == "" || (*preview && *confirm != "") {
		return errors.New("usage: kf import [-preview | -confirm receipt] -format " + strings.Join(transfer.Formats, "|") + " <file>")
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	if *format == "portable" && !bytes.HasPrefix(data, []byte(ageMagic)) {
		return errors.New("portable archives require age encryption")
	}
	source := sha256.Sum256(data)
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
	if *format == "bitwarden-json" {
		data, err = transfer.OpenBitwarden(data, func() (string, error) { return readPassword(os.Stdin, stderr, "Bitwarden export passphrase: ") })
		if err != nil {
			return err
		}
	}
	var report transfer.Report
	items, _, err := transfer.Parse(*format, data, time.Now(), &report)
	if err != nil {
		for i, row := range report.Rows {
			if *preview || row.Status == "failed" {
				fmt.Fprintf(stdout, "%d\t%s\t%s\n", i+1, row.Status, strings.Join(row.Reasons, ","))
			}
		}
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
	files := destinationFiles(id, items, report.Blobs)
	receipt := importReceipt(id, *format, source, entries, c.Projects)
	if *confirm != "" && !hmac.Equal([]byte(receipt), []byte(*confirm)) {
		return errors.New("source or destination changed, run -preview again")
	}
	byName := make(map[string]vault.Item, len(entries)+len(items))
	for _, e := range entries {
		byName[e.Item.Name] = e.Item
	}
	projects := make(map[string]vault.Item)
	for _, p := range c.Projects {
		projects[p.NameKey] = p
	}
	counts := map[string]int{}
	omitted := 0
	for i := range report.Rows {
		row := &report.Rows[i]
		omitted += row.Omitted
		if row.Item >= 0 {
			it := &items[row.Item]
			if it.Kind == vault.ProjectKind {
				if previous, ok := projects[it.NameKey]; ok {
					if !sameImport(previous, *it, true) {
						row.Status = "failed"
						row.Reasons = []string{"project-conflict"}
					} else {
						row.Status = "duplicate"
					}
				}
				projects[it.NameKey] = *it
			} else {
				name := it.Name
				for n := 2; ; n++ {
					previous, ok := byName[name]
					if !ok {
						it.Name = name
						byName[name] = *it
						break
					}
					if sameImport(previous, *it, *format == "keyfold" || *format == "portable") {
						row.Status = "duplicate"
						break
					}
					name = fmt.Sprintf("%s (%d)", it.Name, n)
				}
			}
		}
		counts[row.Status]++
		if *preview || row.Status == "failed" || row.Status == "partial" || row.Status == "skipped" {
			fmt.Fprintf(stdout, "%d\t%s\t%s\n", i+1, row.Status, strings.Join(row.Reasons, ","))
		}
	}
	fmt.Fprintf(stderr, "%d complete, %d partial, %d duplicate, %d skipped, %d failed, %d attachment(s) omitted\n", counts["complete"], counts["partial"], counts["duplicate"], counts["skipped"], counts["failed"], omitted)
	if len(files) > 0 {
		fmt.Fprintf(stderr, "%d distinct attachment(s) verified in source\n", len(files))
	}
	if counts["failed"] > 0 {
		return errors.New("resolve failed records before importing")
	}
	if *preview {
		fmt.Fprintf(stderr, "confirmation: %s\n", receipt)
		return nil
	}
	if err := uploadTransferFiles(c, id, files); err != nil {
		return err
	}
	added := 0
	for i, row := range report.Rows {
		if row.Status != "complete" && row.Status != "partial" {
			continue
		}
		if err := c.Put(client.NewEntry(), items[row.Item], id.Recipient()); err != nil {
			return fmt.Errorf("record %d failed (%d item(s) imported before): %w", i+1, added, err)
		}
		added++
	}
	fmt.Fprintf(stderr, "%d item(s) imported, %d already present\n", added, counts["duplicate"])
	return nil
}

// Bind a preview to the exact input and vault snapshot. A plain digest would
// allow guesses of low-entropy source values from the printed receipt.
func importReceipt(id vault.Identity, format string, source [32]byte, entries []client.Entry, projects []vault.Item) string {
	mac := hmac.New(sha256.New, []byte(id.String()))
	mac.Write([]byte("keyfold-import-v1\x00" + format + "\x00"))
	mac.Write(source[:])
	revisions := make([]string, 0, len(entries)+len(projects))
	for _, e := range entries {
		revisions = append(revisions, e.ID+":"+e.ETag)
	}
	for _, p := range projects {
		raw, _ := json.Marshal(p)
		revisions = append(revisions, string(raw))
	}
	slices.Sort(revisions)
	_ = json.NewEncoder(mac).Encode(revisions)
	return fmt.Sprintf("%x", mac.Sum(nil))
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
	if !compareClassification {
		if b.Environment == "" {
			a.Environment = ""
		}
		if b.Project == "" {
			a.Project = ""
		}
		if b.Specialty == "" {
			a.Specialty = ""
		}
		if len(b.Languages) == 0 {
			a.Languages = nil
		}
		if len(b.Tags) == 0 {
			a.Tags = nil
		}
		if len(b.Attachments) == 0 {
			a.Attachments = nil
		}
	}
	// No separator-based fingerprint: hidden fields, passkeys, TOTP, URLs
	// and classification all distinguish records sharing a login name.
	normalize := func(it vault.Item) []byte {
		it.Name, it.CreatedAt, it.UpdatedAt = "", "", ""
		it.V = 0
		raw, _ := json.Marshal(it)
		return raw
	}
	return bytes.Equal(normalize(a), normalize(b))
}
