// Package transfer converts vault items to and from other password managers'
// export files. It works on plaintext: callers keep it off disk and terminals.
package transfer

import (
	"bytes"
	"cmp"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"keyfold/internal/vault"
)

// Formats lists the import formats; export knows "keyfold" and "bitwarden-json".
var Formats = []string{"keyfold", "bitwarden-json", "1password-1pux", "csv", "keepass-xml", "portable", "bitwarden-zip"}

// kindField carries a kf kind through a Bitwarden login, so a token or an SSH
// passphrase comes back as itself.
const kindField = "keyfold:kind"
const environmentField = "keyfold:environment"

// Import parses an export file. Skipped lists the entries it cannot hold
// (empty cards, unknown types), by name.
func Import(format string, data []byte, now time.Time) (items []vault.Item, skipped []string, err error) {
	return Parse(format, data, now, &Report{})
}

// Parse records one disposition per source row. Item indexes refer to the
// returned slice. Neither the report nor its reasons contain source values.
func Parse(format string, data []byte, now time.Time, report *Report) (items []vault.Item, skipped []string, err error) {
	*report = Report{}
	stamp := now.UTC().Format(time.RFC3339)
	switch format {
	case "keyfold":
		var records []json.RawMessage
		if json.Unmarshal(data, &records) != nil || records == nil {
			return nil, nil, errors.New("invalid Keyfold export")
		}
		for _, raw := range records {
			i := len(items)
			row := report.add(i)
			var it vault.Item
			if json.Unmarshal(raw, &it) != nil {
				row.fail("invalid-record")
				continue
			}
			it, _ = vault.Upgrade(it)
			items = append(items, it)
			row.Omitted = len(items[i].Attachments)
			if row.Omitted > 0 {
				row.loss("attachments")
			}
			items[i].Attachments = nil // their files are not in an export
		}
	case "portable":
		items, err = readPortable(data, report)
	case "bitwarden-zip":
		items, skipped, err = fromBitwardenZIP(data, stamp, report)
	case "bitwarden-json":
		items, skipped, err = fromBitwarden(data, stamp, report)
	case "1password-1pux":
		items, skipped, err = from1PUX(data, stamp, report)
	case "csv":
		items, err = fromCSV(data, stamp, report)
	case "keepass-xml":
		items, err = fromKeePass(data, stamp, report)
	default:
		return nil, nil, fmt.Errorf("unknown format %q (want one of %s)", format, strings.Join(Formats, ", "))
	}
	if err != nil {
		return nil, nil, err
	}
	failed := false
	for i := range report.Rows {
		row := &report.Rows[i]
		if row.Item >= 0 && (vault.Check(items[row.Item]) != nil || items[row.Item].Name == "") {
			row.fail("invalid-record")
		}
		if row.Status == "failed" {
			failed = true
		}
	}
	if failed {
		return nil, nil, errors.New("invalid source records, no items imported")
	}
	return items, skipped, nil
}

// Export encodes items as "keyfold" (the items themselves) or "bitwarden-json".
// Attachments are left out: their files are not part of an export, and a
// reference to a file of this server would dangle anywhere else.
func Export(format string, items []vault.Item) ([]byte, error) {
	items = slices.Clone(items)
	for i := range items {
		items[i].Attachments = nil
	}
	switch format {
	case "keyfold":
		return json.MarshalIndent(items, "", "  ")
	case "bitwarden-json":
		return toBitwarden(items)
	}
	return nil, fmt.Errorf("unknown export format %q (want keyfold or bitwarden-json)", format)
}

func newItem(name, kind, stamp string) vault.Item {
	return vault.Item{V: vault.ItemVersion, Name: name, Kind: kind, CreatedAt: stamp, UpdatedAt: stamp}
}

// --- Bitwarden (unencrypted JSON export) ---

type bwExport struct {
	Encrypted bool       `json:"encrypted"`
	Folders   []bwFolder `json:"folders"`
	Items     []bwItem   `json:"items"`
}

type bwFolder struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type bwItem struct {
	ID              string            `json:"id"`
	FolderID        *string           `json:"folderId"`
	Type            int               `json:"type"`
	Name            string            `json:"name"`
	Notes           *string           `json:"notes"`
	Favorite        bool              `json:"favorite"`
	Fields          []bwField         `json:"fields,omitempty"`
	Login           *bwLogin          `json:"login,omitempty"`
	SecureNote      *bwSecureNote     `json:"secureNote,omitempty"`
	Card            map[string]any    `json:"card,omitempty"`
	Reprompt        int               `json:"reprompt,omitempty"`
	Attachments     []json.RawMessage `json:"attachments,omitempty"`
	Identity        map[string]any    `json:"identity,omitempty"`
	SSHKey          *bwSSHKey         `json:"sshKey,omitempty"`
	PasswordHistory []bwHistory       `json:"passwordHistory,omitempty"`
	CreationDate    string            `json:"creationDate,omitempty"`
	RevisionDate    string            `json:"revisionDate,omitempty"`
}

type bwSecureNote struct {
	Type int `json:"type"`
}

type bwField struct {
	Name  string `json:"name"`
	Value string `json:"value"`
	Type  int    `json:"type"` // 0 text, 1 hidden, 2 boolean
}

type bwLogin struct {
	Credentials []json.RawMessage `json:"fido2Credentials,omitempty"`
	URIs        []bwURI           `json:"uris,omitempty"`
	Username    string            `json:"username,omitempty"`
	Password    string            `json:"password,omitempty"`
	TOTP        string            `json:"totp,omitempty"`
}

type bwURI struct {
	URI   string `json:"uri"`
	Match *int   `json:"match"`
}

type bwSSHKey struct {
	PrivateKey     string `json:"privateKey"`
	PublicKey      string `json:"publicKey"`
	KeyFingerprint string `json:"keyFingerprint"`
}

type bwHistory struct {
	LastUsedDate string `json:"lastUsedDate"`
	Password     string `json:"password"`
}

const (
	bwLoginType    = 1
	bwNoteType     = 2
	bwCardType     = 3
	bwIdentityType = 4
	bwSSHKeyType   = 5
)

func fromBitwarden(data []byte, stamp string, report *Report) ([]vault.Item, []string, error) {
	var ex struct {
		Encrypted bool
		Folders   []bwFolder
		Items     []json.RawMessage
	}
	if err := json.Unmarshal(data, &ex); err != nil || ex.Items == nil {
		return nil, nil, errors.New("not a Bitwarden JSON export")
	}
	if ex.Encrypted {
		return nil, nil, errors.New("open the protected Bitwarden export before converting it")
	}
	folders := map[string]string{}
	for _, f := range ex.Folders {
		folders[f.ID] = f.Name
	}
	var items []vault.Item
	var skipped []string
	for _, raw := range ex.Items {
		row := report.add(len(items))
		var b bwItem
		if json.Unmarshal(raw, &b) != nil || b.Type == 0 {
			row.fail("invalid-record")
			continue
		}
		row.Omitted = len(b.Attachments)
		if b.Type == bwCardType && len(b.Card) == 0 && len(b.Fields) == 0 {
			row.skip("empty-card")
			skipped = append(skipped, b.Name)
			continue
		}
		if row.Omitted > 0 {
			row.loss("attachments")
		}
		if len(b.PasswordHistory) > vault.MaxHistory {
			row.loss("history-limit")
		}
		it := newItem(b.Name, "login", stamp)
		it.CreatedAt = cmp.Or(b.CreationDate, stamp)
		it.UpdatedAt = cmp.Or(b.RevisionDate, stamp)
		it.Favorite = b.Favorite
		it.Reprompt = b.Reprompt != 0
		if b.FolderID != nil {
			it.Folder = folders[*b.FolderID]
			if _, ok := folders[*b.FolderID]; !ok {
				row.loss("unknown-folder")
			}
		}
		note := ""
		if b.Notes != nil {
			note = *b.Notes
		}
		switch b.Type {
		case bwLoginType:
			it.Note = note
			if b.Login != nil {
				importCredentials(&it, row, b.Login.Credentials)
				it.Username, it.Value, it.TOTP = b.Login.Username, b.Login.Password, b.Login.TOTP
				for i, u := range b.Login.URIs {
					if u.Match != nil {
						it.Fields = append(it.Fields, vault.Field{Name: matchField + strconv.Itoa(i), Value: strconv.Itoa(*u.Match)})
					}
					it.URLs = append(it.URLs, u.URI)
				}
			}
		case bwNoteType:
			it.Kind, it.Value = "note", note
		case bwCardType, bwIdentityType:
			it.Kind, it.Note = "identity", note
			if b.Type == bwCardType {
				it.Kind = "card"
				b.Identity = b.Card
			}
			keys := make([]string, 0, len(b.Identity))
			for k := range b.Identity {
				keys = append(keys, k)
			}
			slices.Sort(keys)
			for _, k := range keys {
				if s, ok := b.Identity[k].(string); ok && s != "" {
					it.Fields = append(it.Fields, vault.Field{Name: k, Value: s, Hidden: sensitive(k)})
				} else if b.Identity[k] != nil && b.Identity[k] != "" {
					row.loss("structured-field")
				}
			}
		case bwSSHKeyType:
			it.Kind, it.Note = "ssh-key", note
			if b.SSHKey != nil {
				it.SSHKey = &vault.SSHKey{Private: b.SSHKey.PrivateKey, Public: b.SSHKey.PublicKey, Fingerprint: b.SSHKey.KeyFingerprint}
			}
		default:
			row.skip("unsupported-type")
			skipped = append(skipped, b.Name)
			continue
		}
		for _, f := range b.Fields {
			if f.Type > 1 {
				row.loss("field-type")
			}
			if f.Type == 0 && b.Type == bwLoginType && f.Name == kindField && slices.Contains(vault.Kinds, f.Value) {
				it.Kind = f.Value
				continue
			}
			if f.Type == 0 && f.Name == environmentField && f.Value != "" && vault.CheckEnvironment(f.Value) == nil {
				it.Environment = f.Value
				continue
			}
			it.Fields = append(it.Fields, vault.Field{Name: f.Name, Value: f.Value, Hidden: f.Type == 1})
		}
		for _, h := range b.PasswordHistory {
			if len(it.History) < vault.MaxHistory {
				it.History = append(it.History, vault.Revision{Value: h.Password, ChangedAt: h.LastUsedDate})
			}
		}
		items = append(items, it)
	}
	return items, skipped, nil
}

func toBitwarden(items []vault.Item) ([]byte, error) {
	ex := bwExport{Folders: []bwFolder{}, Items: []bwItem{}}
	folderIDs := map[string]string{}
	for i, it := range items {
		b := bwItem{
			ID: fmt.Sprintf("kf-%d", i), Name: it.Name, Favorite: it.Favorite,
			CreationDate: it.CreatedAt, RevisionDate: it.UpdatedAt,
		}
		if it.Folder != "" {
			id, ok := folderIDs[it.Folder]
			if !ok {
				id = fmt.Sprintf("kf-folder-%d", len(folderIDs))
				folderIDs[it.Folder] = id
				ex.Folders = append(ex.Folders, bwFolder{ID: id, Name: it.Folder})
			}
			b.FolderID = &id
		}
		note := it.Note
		if it.Reprompt {
			b.Reprompt = 1
		}
		switch it.Kind {
		case "card":
			b.Type = bwCardType
			b.Card = map[string]any{}
		case "identity":
			b.Type = bwIdentityType
			b.Identity = map[string]any{}
		case "note":
			b.Type, b.SecureNote = bwNoteType, &bwSecureNote{}
			note = strings.Join(slices.DeleteFunc([]string{it.Value, it.Note}, func(s string) bool { return s == "" }), "\n\n")
		case "ssh-key":
			b.Type = bwSSHKeyType
			if it.SSHKey != nil {
				b.SSHKey = &bwSSHKey{PrivateKey: it.SSHKey.Private, PublicKey: it.SSHKey.Public, KeyFingerprint: it.SSHKey.Fingerprint}
			}
		default:
			b.Type = bwLoginType
			keys, err := exportCredentials(it.Passkeys)
			if err != nil {
				return nil, errors.New("unsupported passkey in Bitwarden export")
			}
			b.Login = &bwLogin{Credentials: keys, Username: it.Username, Password: it.Value, TOTP: it.TOTP}
			for _, u := range it.URLs {
				b.Login.URIs = append(b.Login.URIs, bwURI{URI: u})
			}
			if it.Kind != "login" {
				b.Fields = append(b.Fields, bwField{Name: kindField, Value: it.Kind})
			}
		}
		if note != "" {
			b.Notes = &note
		}
		if it.Environment != "" {
			b.Fields = append(b.Fields, bwField{Name: environmentField, Value: it.Environment})
		}
		for _, f := range it.Fields {
			if putStructured(&b, f) {
				continue
			}
			t := 0
			if f.Hidden {
				t = 1
			}
			b.Fields = append(b.Fields, bwField{Name: f.Name, Value: f.Value, Type: t})
		}
		for _, h := range it.History {
			b.PasswordHistory = append(b.PasswordHistory, bwHistory{LastUsedDate: h.ChangedAt, Password: h.Value})
		}
		ex.Items = append(ex.Items, b)
	}
	return json.MarshalIndent(ex, "", "  ")
}

// --- 1Password (.1pux: a zip holding export.data) ---

type opExport struct {
	Accounts []struct {
		Vaults []struct {
			Attrs struct {
				Name string `json:"name"`
			} `json:"attrs"`
			Items []opItem `json:"items"`
		} `json:"vaults"`
	} `json:"accounts"`
}

type opDocument struct {
	ID   string `json:"documentId"`
	Name string `json:"fileName"`
	Size *int64 `json:"decryptedSize"`
}

func attachDocument(it *vault.Item, d opDocument, files map[string][]byte, report *Report, row *Row) {
	data, ok := files["files/"+d.ID+"__"+d.Name]
	if !ok || d.ID == "" || d.Name == "" || strings.ContainsAny(d.ID+d.Name, "/\\") || d.Size != nil && *d.Size != int64(len(data)) {
		row.Omitted++
		row.loss("missing-or-invalid-document")
		return
	}
	ref := NewRef(d.Name, data)
	report.Blobs[ref.ID] = data
	it.Attachments = append(it.Attachments, ref)
}

type opItem struct {
	CategoryUUID string `json:"categoryUuid"`
	FavIndex     int    `json:"favIndex"`
	CreatedAt    int64  `json:"createdAt"`
	UpdatedAt    int64  `json:"updatedAt"`
	State        string `json:"state"`
	Overview     struct {
		Tags  []string `json:"tags"`
		Title string   `json:"title"`
		URL   string   `json:"url"`
		URLs  []struct {
			URL string `json:"url"`
		} `json:"urls"`
	} `json:"overview"`
	Details struct {
		Document    *opDocument `json:"documentAttributes"`
		LoginFields []struct {
			Value       string `json:"value"`
			Designation string `json:"designation"`
		} `json:"loginFields"`
		NotesPlain string `json:"notesPlain"`
		Password   string `json:"password"`
		Sections   []struct {
			Fields []struct {
				Title string                     `json:"title"`
				ID    string                     `json:"id"`
				Value map[string]json.RawMessage `json:"value"`
			} `json:"fields"`
		} `json:"sections"`
		PasswordHistory []struct {
			Value string `json:"value"`
			Time  int64  `json:"time"`
		} `json:"passwordHistory"`
	} `json:"details"`
}

// 1Password category ids.
var opKinds = map[string]string{
	"001": "login", "005": "login", "003": "note", "004": "identity",
	"006": "note", "112": "token", "114": "ssh-key",
}

func unixDate(sec int64, fallback string) string {
	if sec <= 0 {
		return fallback
	}
	return time.Unix(sec, 0).UTC().Format(time.RFC3339)
}

func from1PUX(data []byte, stamp string, report *Report) ([]vault.Item, []string, error) {
	files, err := readArchive(data)
	if err != nil {
		return nil, nil, err
	}
	report.Blobs = map[string][]byte{}
	raw := files["export.data"]
	var ex opExport
	if raw == nil || json.Unmarshal(raw, &ex) != nil {
		return nil, nil, errors.New("the .1pux file has no readable export.data")
	}
	var items []vault.Item
	var skipped []string
	for _, a := range ex.Accounts {
		for _, v := range a.Vaults {
			for _, o := range v.Items {
				row := report.add(len(items))
				kind, ok := opKinds[o.CategoryUUID]
				if o.CategoryUUID == "002" && len(o.Details.Sections) > 0 {
					kind = "card"
					ok = true
				}
				if !ok || o.State == "trashed" {
					row.skip("unsupported-category")
					if o.State == "trashed" {
						row.skip("trashed")
					}
					skipped = append(skipped, o.Overview.Title)
					continue
				}
				it := newItem(o.Overview.Title, kind, stamp)
				it.CreatedAt = unixDate(o.CreatedAt, stamp)
				it.UpdatedAt = unixDate(o.UpdatedAt, it.CreatedAt)
				it.Favorite = o.FavIndex > 0
				it.Folder = v.Attrs.Name
				it.Tags = o.Overview.Tags
				if o.Details.Document != nil {
					attachDocument(&it, *o.Details.Document, files, report, row)
				}
				if len(o.Details.PasswordHistory) > vault.MaxHistory {
					row.loss("history-limit")
				}
				it.Value = o.Details.Password
				if kind == "note" {
					it.Value = o.Details.NotesPlain
				} else {
					it.Note = o.Details.NotesPlain
				}
				for _, f := range o.Details.LoginFields {
					switch f.Designation {
					case "username":
						it.Username = f.Value
					case "password":
						it.Value = f.Value
					default:
						if f.Value != "" {
							row.loss("login-field")
						}
					}
				}
				for _, u := range o.Overview.URLs {
					it.URLs = append(it.URLs, u.URL)
				}
				if o.Overview.URL != "" && !slices.Contains(it.URLs, o.Overview.URL) {
					it.URLs = append(it.URLs, o.Overview.URL)
				}
				for _, s := range o.Details.Sections {
					for _, f := range s.Fields {
						if file, ok := f.Value["file"]; ok {
							var doc opDocument
							if json.Unmarshal(file, &doc) != nil {
								row.loss("invalid-document")
								row.Omitted++
							} else {
								attachDocument(&it, doc, files, report, row)
							}
							continue
						}
						if !opField(&it, f.Title, f.ID, f.Value) {
							row.loss("section-field")
						}
					}
				}
				for _, h := range o.Details.PasswordHistory {
					if len(it.History) < vault.MaxHistory {
						it.History = append(it.History, vault.Revision{Value: h.Value, ChangedAt: unixDate(h.Time, stamp)})
					}
				}
				items = append(items, it)
			}
		}
	}
	return items, skipped, nil
}

// opField maps one section field: a TOTP, an SSH key, an API credential, or
// a custom field when its value is a plain string.
func opField(it *vault.Item, title, id string, value map[string]json.RawMessage) bool {
	if len(value) != 1 {
		return false
	}
	for typ, raw := range value {
		if typ == "sshKey" {
			var k struct {
				PrivateKey string `json:"privateKey"`
				Metadata   struct {
					PublicKey   string `json:"publicKey"`
					Fingerprint string `json:"fingerprint"`
				} `json:"metadata"`
			}
			if json.Unmarshal(raw, &k) == nil && k.PrivateKey != "" {
				it.SSHKey = &vault.SSHKey{Private: k.PrivateKey, Public: k.Metadata.PublicKey, Fingerprint: k.Metadata.Fingerprint}
				return true
			}
			return false
		}
		if it.Kind == "identity" && typ == "address" {
			var a struct{ Street, City, Country, Zip, State string }
			if json.Unmarshal(raw, &a) != nil {
				return false
			}
			for _, f := range []vault.Field{{Name: "address1", Value: a.Street}, {Name: "city", Value: a.City}, {Name: "country", Value: a.Country}, {Name: "postalCode", Value: a.Zip}, {Name: "state", Value: a.State}} {
				if f.Value != "" {
					it.Fields = append(it.Fields, f)
				}
			}
			return true
		}
		if it.Kind == "card" && id == "expiry" {
			text := strings.Trim(string(raw), `"`)
			if _, err := time.Parse("200601", text); err != nil {
				return false
			}
			it.Fields = append(it.Fields, vault.Field{Name: "expYear", Value: text[:4]}, vault.Field{Name: "expMonth", Value: text[4:]})
			return true
		}
		if it.Kind == "card" {
			id = cmp.Or(map[string]string{"ccnum": "number", "cvv": "code", "cardholder": "cardholderName", "type": "brand"}[id], id)
		}
		if it.Kind == "identity" {
			id = cmp.Or(map[string]string{"firstname": "firstName", "lastname": "lastName", "initial": "middleName", "defphone": "phone"}[id], id)
		}
		var s string
		if json.Unmarshal(raw, &s) != nil || s == "" {
			return false
		}
		switch {
		case it.Kind == "card" && cardKeys[id] || it.Kind == "identity" && slices.Contains(identityKeys, id):
			it.Fields = append(it.Fields, vault.Field{Name: id, Value: s, Hidden: sensitive(id) || typ == "concealed"})
		case typ == "totp" || strings.HasPrefix(id, "TOTP_"):
			it.TOTP = s
		case it.Kind == "token" && id == "credential" && it.Value == "":
			it.Value = s
		default:
			it.Fields = append(it.Fields, vault.Field{Name: cmp.Or(title, id), Value: s, Hidden: typ == "concealed"})
		}
	}
	return true
}

// --- CSV (Chrome, Firefox, Bitwarden, 1Password and others) ---

// csvColumns maps the header names used by the common exporters.
var csvColumns = map[string]string{
	"name": "name", "title": "name",
	"url": "url", "login_uri": "url", "website": "url", "origin": "url",
	"username": "username", "login_username": "username", "user": "username",
	"password": "password", "login_password": "password",
	"totp": "totp", "login_totp": "totp", "otpauth": "totp",
	"notes": "note", "note": "note", "extra": "note",
	"folder": "folder", "grouping": "folder",
	"favorite": "favorite", "fav": "favorite",
	"type": "type",
}

func fromCSV(data []byte, stamp string, report *Report) ([]vault.Item, error) {
	r := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))))
	r.FieldsPerRecord = -1
	rows, err := r.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("invalid CSV: %w", err)
	}
	if len(rows) < 1 {
		return nil, errors.New("empty CSV")
	}
	col := map[string]int{}
	for i, h := range rows[0] {
		if k, ok := csvColumns[strings.ToLower(strings.TrimSpace(h))]; ok {
			if _, seen := col[k]; !seen {
				col[k] = i
			}
		}
	}
	if _, ok := col["name"]; !ok {
		if _, ok := col["url"]; !ok {
			return nil, errors.New("the CSV header has neither a name nor a url column")
		}
	}
	get := func(row []string, k string) string {
		if i, ok := col[k]; ok && i < len(row) {
			return strings.TrimSpace(row[i])
		}
		return ""
	}
	var items []vault.Item
	for n, row := range rows[1:] {
		result := report.add(n)
		for i, v := range row {
			if v == "" {
				continue
			}
			if i >= len(rows[0]) {
				result.loss("extra-column")
				continue
			}
			key := csvColumns[strings.ToLower(strings.TrimSpace(rows[0][i]))]
			if key == "" || col[key] != i {
				result.loss("unmapped-column")
			}
		}
		name := cmp.Or(get(row, "name"), get(row, "url"), fmt.Sprintf("import-%d", n+1))
		it := newItem(name, "login", stamp)
		it.Username, it.Value, it.TOTP, it.Note, it.Folder = get(row, "username"), get(row, "password"), get(row, "totp"), get(row, "note"), get(row, "folder")
		if u := get(row, "url"); u != "" {
			it.URLs = []string{u}
		}
		fav := strings.ToLower(get(row, "favorite"))
		it.Favorite = fav == "1" || fav == "true" || fav == "yes"
		if strings.EqualFold(get(row, "type"), "note") {
			it.Kind, it.Value, it.Note = "note", it.Note, ""
		}
		items = append(items, it)
	}
	return items, nil
}
