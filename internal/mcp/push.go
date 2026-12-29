package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"keyfold/internal/access"
	"keyfold/internal/client"
	"keyfold/internal/vault"
)

// pushEnv writes vault values into the env file of a declared source, the
// file Shuttle's host backend reads. kf reads the file, changes only the
// lines of the requested keys and writes it back in one rename; the result
// holds statuses only. A value of the file is replaced only when the vault
// holds it (current value or history), so none is lost.

type pushInput struct {
	Target    string            `json:"target" jsonschema:"alias of a source declared with \"push\": true in ~/.config/keyfold/sources.json"`
	Keys      []string          `json:"keys" jsonschema:"variables to write"`
	Items     map[string]string `json:"items,omitempty" jsonschema:"vault item per key; default <target>.<KEY>"`
	Apply     bool              `json:"apply,omitempty" jsonschema:"write the file; without it nothing is written"`
	Overwrite bool              `json:"overwrite,omitempty" jsonschema:"replace a value the vault does not know, after keeping it in the item's history"`
}

type pushedKey struct {
	Key    string `json:"key"`
	Item   string `json:"item"`
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
}

type pushOutput struct {
	Target  string      `json:"target"`
	Applied bool        `json:"applied"`
	Keys    []pushedKey `json:"keys"`
}

const pushDescription = "Write values of the vault into the env file of a source the user declared with \"push\": true in ~/.config/keyfold/sources.json, the file Shuttle's host backend reads. Each key takes the value of the item <target>.<KEY>, or of the item named in items. " +
	"Without apply nothing is written: the result gives each key's status. added: absent or empty in the file. unchanged: the file holds the vault value. updated: the file holds an older value of the item (from its history). conflict: the file holds a value the vault does not know; it is left alone, unless overwrite is set: the value then goes to the item's history before the line is rewritten (reason overwrite). missing: no item, or an empty value. refused: reason environment (the item's environment differs from the source's), kind (only token, login and ssh-passphrase), multiline, encoding (no way to write it that Shuttle reads back), key (not a variable name). " +
	"Only the lines of the keys change; the file keeps its owner and mode and is replaced in one rename, refused if it changed since it was read. No value is returned or put on a command line. Run shuttle deploy afterwards to publish the new values. The vault must be unlocked first with `kf unlock`."

// pushKinds are the kinds whose value is one secret string.
var pushKinds = []string{"token", "login", "ssh-passphrase"}

// maxPushFile is the largest env file Shuttle reads (maxHostSecretsEnvFileBytes).
const maxPushFile = 1 << 20

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// The two failures of the write script that kf names.
const (
	pushChanged    = "kf-push: the file changed since it was read"
	pushNotRegular = "kf-push: not a regular file"
)

// pushReadScript prints $1 if it is a regular file, not a symlink, as
// Shuttle's root helper requires.
const pushReadScript = `[ -f "$1" ] && [ ! -L "$1" ] || { echo "` + pushNotRegular + `" >&2; exit 3; }
exec cat -- "$1"`

// pushWriteScript replaces $1 with stdin if its sha256 is still $2. The
// temporary file is made next to it, mode 600 by mktemp, then given the
// owner and mode of $1: the rename is atomic and no other account can read
// the new content meanwhile.
const pushWriteScript = `set -eu
f=$1
[ -f "$f" ] && [ ! -L "$f" ] || { echo "` + pushNotRegular + `" >&2; exit 3; }
t=$(mktemp "$(dirname -- "$f")/.kf-push.XXXXXX")
trap 'rm -f -- "$t"' EXIT
cat > "$t"
chown --reference="$f" -- "$t"
chmod --reference="$f" -- "$t"
[ "$(sha256sum -- "$f" | cut -d ' ' -f 1)" = "$2" ] || { echo "` + pushChanged + `" >&2; exit 4; }
mv -f -- "$t" "$f"
trap - EXIT`

// shuttleLine reads a line of the file as Shuttle does (host_secrets.go,
// parseHostSecretEnvFile): trimmed, "export " dropped, cut at the first "=",
// one pair of outer quotes removed, no escapes, no comment after a value.
func shuttleLine(line string) (key, value string, ok bool) {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return "", "", false
	}
	line = strings.TrimPrefix(line, "export ")
	key, value, ok = strings.Cut(line, "=")
	if !ok {
		return "", "", false
	}
	key, value = strings.TrimSpace(key), strings.TrimSpace(value)
	if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') && value[len(value)-1] == value[0] {
		value = value[1 : len(value)-1]
	}
	return key, value, true
}

// envFile is the env file split in lines, each with its own line ending.
type envFile struct{ lines []string }

func splitEnv(data []byte) envFile {
	return envFile{lines: strings.SplitAfter(string(data), "\n")}
}

func (f envFile) bytes() []byte { return []byte(strings.Join(f.lines, "")) }

// lookup returns what Shuttle deploys for key, the last non-empty value, and
// the line holding it; with no value, the last line that sets key empty, or -1.
func (f envFile) lookup(key string) (string, int) {
	value, at, empty := "", -1, -1
	for i, line := range f.lines {
		k, v, ok := shuttleLine(line)
		if !ok || k != key {
			continue
		}
		if v == "" {
			empty = i
		} else {
			value, at = v, i
		}
	}
	if at < 0 {
		return "", empty
	}
	return value, at
}

// set writes key=value on line i, or appends it when i is -1. The rewritten
// line keeps its indentation, its "export " and its line ending.
func (f *envFile) set(i int, key, encoded string) {
	if i < 0 {
		if n := len(f.lines); n > 0 && f.lines[n-1] != "" && !strings.HasSuffix(f.lines[n-1], "\n") {
			f.lines[n-1] += "\n"
		}
		f.lines = append(f.lines, key+"="+encoded+"\n")
		return
	}
	line := f.lines[i]
	end := line[len(strings.TrimRight(line, "\r\n")):]
	body := strings.TrimRight(line, "\r\n")
	indent := body[:len(body)-len(strings.TrimLeft(body, " \t"))]
	export := ""
	if strings.HasPrefix(strings.TrimSpace(body), "export ") {
		export = "export "
	}
	f.lines[i] = indent + export + key + "=" + encoded + end
}

// encodeEnvValue writes value so that Shuttle and kf.importEnv both read it
// back unchanged: bare, else in single quotes, else in double quotes. It
// returns the refusal reason when no form works.
func encodeEnvValue(value string) (string, string) {
	if strings.ContainsAny(value, "\n\r") {
		return "", "multiline"
	}
	for _, encoded := range []string{value, "'" + value + "'", `"` + value + `"`} {
		if readsBack(encoded, value) {
			return encoded, ""
		}
	}
	return "", "encoding"
}

func readsBack(encoded, value string) bool {
	_, shuttle, ok := shuttleLine("K=" + encoded)
	_, kf := parseEnv([]byte("K=" + encoded + "\n"))
	return ok && shuttle == value && kf["K"] == value
}

// Both delivery transports enforce the same item and rotation rules.
func (k *pushedKey) resolve(entries []client.Entry, environment string) (vault.Item, bool) {
	e, ok := client.Find(entries, k.Item)
	switch {
	case !envName.MatchString(k.Key):
		k.Status, k.Reason = "refused", "key"
	case !ok || e.Item.Value == "":
		k.Status = "missing"
	case !slices.Contains(pushKinds, e.Item.Kind):
		k.Status, k.Reason = "refused", "kind"
	case e.Item.Environment != "" && environment != "" && e.Item.Environment != environment:
		k.Status, k.Reason = "refused", "environment"
	default:
		return e.Item, true
	}
	return vault.Item{}, false
}

func pushStatus(item vault.Item, current string) string {
	switch {
	case current == "":
		return "added"
	case current == item.Value:
		return "unchanged"
	case slices.ContainsFunc(item.History, func(h vault.Revision) bool { return h.Value == current }):
		return "updated"
	default:
		return "conflict"
	}
}

func pushEnv(ctx context.Context, base string, in pushInput) (pushOutput, error) {
	src, err := loadSource(in.Target)
	if err != nil {
		return pushOutput{}, err
	}
	if !src.Push {
		return pushOutput{}, fmt.Errorf("source %q may be read, not written: the user adds \"push\": true to it in sources.json", in.Target)
	}
	if len(in.Keys) == 0 {
		return pushOutput{}, errors.New("keys is empty")
	}
	c := &client.Client{Base: base, Ctx: ctx}
	id, entries, err := c.Open()
	if err != nil {
		return pushOutput{}, err
	}
	defer c.Logout()

	data, err := runOnSource(ctx, src, "sh -c "+shellQuote(pushReadScript)+" sh "+shellQuote(src.Path), nil)
	if err != nil {
		return pushOutput{}, err
	}
	if len(data) > maxPushFile {
		return pushOutput{}, fmt.Errorf("%s is %d bytes, over the %d Shuttle reads", src.Path, len(data), maxPushFile)
	}
	sum := sha256.Sum256(data)
	file := splitEnv(data)
	now := time.Now().UTC().Format(time.RFC3339)
	out := pushOutput{Target: in.Target, Keys: []pushedKey{}}
	archive := map[string]string{} // item name: file value to keep in its history
	changed := false
	for _, key := range in.Keys {
		r := pushedKey{Key: key, Item: in.Items[key]}
		if r.Item == "" {
			r.Item = in.Target + "." + key
		}
		out.Keys = append(out.Keys, r)
		res := &out.Keys[len(out.Keys)-1]
		item, ok := res.resolve(entries, src.Environment)
		if !ok {
			continue
		}
		encoded, reason := encodeEnvValue(item.Value)
		if reason != "" {
			res.Status, res.Reason = "refused", reason
			continue
		}
		current, line := file.lookup(key)
		res.Status = pushStatus(item, current)
		switch res.Status {
		case "unchanged":
			continue
		case "conflict":
			if !in.Overwrite {
				continue
			}
			res.Reason = "overwrite"
			archive[r.Item] = current
		}
		file.set(line, key, encoded)
		changed = true
	}
	if !in.Apply || !changed {
		return out, nil
	}
	// The values about to be replaced go to the vault first: if the write
	// fails, a rerun finds them in the history and reports updated.
	for name, value := range archive {
		e, _ := client.Find(entries, name)
		it, _ := vault.Upgrade(e.Item)
		it.History = append([]vault.Revision{{Value: value, ChangedAt: now}}, it.History...)
		if len(it.History) > vault.MaxHistory {
			it.History = it.History[:vault.MaxHistory]
		}
		it.UpdatedAt = now
		if err := c.Put(e, it, id.Recipient()); err != nil {
			return pushOutput{}, fmt.Errorf("%s: keeping the file value in its history: %w", name, err)
		}
	}
	remote := "sh -c " + shellQuote(pushWriteScript) + " sh " + shellQuote(src.Path) + " " + hex.EncodeToString(sum[:])
	if _, err := runOnSource(ctx, src, remote, strings.NewReader(string(file.bytes()))); err != nil {
		return pushOutput{}, err
	}
	out.Applied = true
	return out, nil
}

// CheckLocalItem applies the delivery checks when an owner links a project.
// It returns neither the credential nor any other field of the vault entry.
func CheckLocalItem(entries []client.Entry, key, name string) error {
	k := pushedKey{Key: key, Item: name}
	item, ok := k.resolve(entries, "local")
	if !ok || strings.ContainsAny(item.Value, "\x00\r\n") {
		return errors.New("choose a single-line token, login or SSH passphrase with environment local or unset")
	}
	return nil
}

// ValidateDelivery checks the private binding, without opening the vault or file.
func ValidateDelivery(r access.Rule) error {
	if r.Kind != "deliver" || !r.Approval || r.Public || r.Ref != "" || r.Item == "" || !envName.MatchString(r.Key) {
		return errors.New("delivery requires approval, a vault item and a variable name")
	}
	if (r.Target == "") == (r.LocalEnv == "") || r.LocalEnv != "" && !validLocalEnv(r.LocalEnv) {
		return errors.New("choose one delivery target or an absolute localEnv path to a .env or .env.* file")
	}
	return nil
}

// Deliver applies one owner-approved mapping. Keep source and vault details
// (including errors and per-key reasons) on the owner side.
func Deliver(ctx context.Context, base string, r access.Rule) (any, error) {
	if err := ValidateDelivery(r); err != nil {
		return nil, err
	}
	if r.LocalEnv != "" {
		if CheckLocalTarget(r.LocalEnv) != nil {
			return nil, errors.New("delivery refused")
		}
		c := &client.Client{Base: base, Ctx: ctx}
		_, entries, err := c.Open()
		if err != nil {
			return nil, errors.New("delivery failed")
		}
		defer c.Logout()
		k := pushedKey{Key: r.Key, Item: r.Item}
		item, ok := k.resolve(entries, "local")
		if !ok {
			return nil, errors.New("delivery refused")
		}
		return DeliverLocal(ctx, r, item)
	}
	out, err := pushEnv(ctx, base, pushInput{Target: r.Target, Keys: []string{r.Key}, Items: map[string]string{r.Key: r.Item}, Apply: true})
	if err != nil || len(out.Keys) != 1 {
		return nil, errors.New("delivery failed")
	}
	return deliveryResult(out.Keys[0].Status)
}

// DeliverLocal also serves a one-time folder grant, which has no identity
// or access to the rest of the vault.
func DeliverLocal(ctx context.Context, r access.Rule, item vault.Item) (any, error) {
	if ValidateDelivery(r) != nil || r.LocalEnv == "" || item.Value == "" {
		return nil, errors.New("delivery refused")
	}
	status, err := writeLocalEnv(ctx, r.LocalEnv, r.Key, item)
	if err != nil {
		return nil, errors.New("delivery failed")
	}
	return deliveryResult(status)
}

func deliveryResult(status string) (any, error) {
	switch status {
	case "added", "updated", "unchanged":
		return map[string]string{"status": status}, nil
	case "conflict":
		return nil, errors.New("delivery conflict")
	default:
		return nil, errors.New("delivery refused")
	}
}
