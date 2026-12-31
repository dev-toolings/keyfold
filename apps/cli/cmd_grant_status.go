package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"reflect"
	"slices"
	"time"

	"keyfold/internal/access"
	"keyfold/internal/client"
	"keyfold/internal/vault"
)

func changeGrant(c *client.Client, action, item string, in *os.File, password func(string) (string, error), out io.Writer) error {
	if action != "renew" && action != "ungrant" {
		return errors.New(grantUsage)
	}
	return authorizeGrant(c, action, []string{item}, in, password, out)
}

func readSealedItem(g standingGrant) (vault.Item, error) {
	data, err := sealGrant(grantName(g.Server, g.Item), g.Sealed, "decrypt")
	var item vault.Item
	if err != nil || json.Unmarshal(data, &item) != nil || item.Name != g.Item {
		return vault.Item{}, errors.New("cannot verify standing grant")
	}
	return item, nil
}

// Renew only fields present in the approved copy. A new field or a
// previously absent secret requires a new owner-authorized grant.
func renewFields(old, latest vault.Item) vault.Item {
	next := vault.Item{Name: old.Name, Kind: latest.Kind}
	if old.Value != "" {
		next.Value = latest.Value
	}
	if old.Note != "" {
		next.Note = latest.Note
	}
	if old.Username != "" {
		next.Username = latest.Username
	}
	if old.TOTP != "" {
		next.TOTP = latest.TOTP
	}
	next.URLs = latest.URLs[:min(len(old.URLs), len(latest.URLs))]
	for _, field := range old.Fields {
		if i := slices.IndexFunc(latest.Fields, func(f vault.Field) bool { return f.Name == field.Name }); i >= 0 {
			next.Fields = append(next.Fields, latest.Fields[i])
		}
	}
	return next
}

func grantStatus(c *client.Client, out io.Writer) error {
	if os.Getenv(access.SocketEnv) != "" {
		return errors.New("grant status requires the owner account")
	}
	grants, err := readGrants(c.Base)
	if err != nil {
		return err
	}
	if len(grants) == 0 {
		return reportGrants(grants, nil, false, out)
	}
	_, entries, err := c.Open()
	if err == nil {
		defer c.Logout()
	}
	return reportGrants(grants, entries, err == nil && c.Whole() == nil, out)
}

func reportGrants(grants []standingGrant, entries []client.Entry, complete bool, out io.Writer) error {
	type report struct {
		Item    string    `json:"item"`
		Granted time.Time `json:"granted"`
		Status  string    `json:"status"`
	}
	results := make([]report, 0, len(grants))
	for _, g := range grants {
		state := "unknown"
		if complete {
			entry, ok := client.Find(entries, g.Item)
			if !ok {
				state = "deleted"
			} else if item, err := readSealedItem(g); err == nil {
				next := renewFields(item, entry.Item)
				if len(next.URLs) == 0 {
					next.URLs = nil
				}
				state = "changed"
				if reflect.DeepEqual(item, next) {
					state = "current"
				}
			}
		}
		results = append(results, report{g.Item, g.Granted, state})
	}
	return json.NewEncoder(out).Encode(results)
}
