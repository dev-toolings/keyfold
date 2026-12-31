package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strconv"

	"golang.org/x/term"

	"keyfold/internal/client"
	"keyfold/internal/store"
	"keyfold/internal/vault"
)

type familyCollection struct {
	Grants     map[string]string `json:"grants"`
	Access     string            `json:"access"`
	Recipients map[string]string `json:"recipients,omitempty"`
	Items      map[string][]byte `json:"items,omitempty"`
	ItemIDs    []string          `json:"itemIds"`
	Accounts   []string          `json:"accounts"`
}
type familyView struct {
	Groups map[string]map[string]bool                                     `json:"groups,omitempty"`
	Events []struct{ At, Actor, Action, Target, Role, Collection string } `json:"events,omitempty"`

	Revision int64  `json:"revision"`
	Self     string `json:"self"`
	Members  map[string]struct {
		Role string `json:"role"`
	} `json:"members"`
	Invites     map[string]struct{ Status, Expires string } `json:"invites"`
	Collections map[string]familyCollection                 `json:"collections"`
	Transfer    string                                      `json:"transfer,omitempty"`
}

func (view familyView) status(out io.Writer) error {
	// Never print recipient keys or encrypted records, even to a pipe.
	view.Collections = maps.Clone(view.Collections)
	for key, c := range view.Collections {
		c.Accounts = slices.Sorted(maps.Keys(c.Recipients))
		c.ItemIDs = slices.Sorted(maps.Keys(c.Items))
		c.Recipients = nil
		c.Items = nil
		view.Collections[key] = c
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(view)
}

func familyEnvelopes(it vault.Item, recipients map[string]string) (map[string][]byte, error) {
	if len(recipients) == 0 {
		return nil, errors.New("no authorized recipients")
	}
	if len(it.Attachments) > 0 || len(it.Passkeys) > 0 || it.Kind == vault.ProjectKind || it.Reprompt || it.Archived {
		return nil, errors.New("share an active ordinary record without files, passkeys or password reprompt")
	}
	// A collection contains an independent copy. Never share prior passwords,
	// personal classification, local favorites or SSH agent authorization.
	it.Project, it.Environment, it.Folder, it.Specialty = "", "", "", ""
	it.History, it.Tags, it.Languages = nil, nil, nil
	it.Favorite = false
	if it.SSHKey != nil {
		key := *it.SSHKey
		key.Agent = false
		it.SSHKey = &key
	}
	it, _ = vault.Upgrade(it)
	out := make(map[string][]byte, len(recipients))
	for account, key := range recipients {
		recipient, err := vault.ParseRecipient(key)
		if err != nil || fmt.Sprintf("%x", sha256.Sum256([]byte(recipient.String()))) != account {
			return nil, errors.New("collection recipient mismatch")
		}
		ct, err := vault.EncryptItem(it, recipient)
		if err != nil {
			return nil, errors.New("could not encrypt shared item")
		}
		out[account] = ct
	}
	return out, nil
}

const familyPath = "/api/v1/family"

var familyUsage = errors.New("usage: kf family status | invite|revoke|remove|transfer ACCOUNT | accept|leave|accept-transfer | role ACCOUNT ROLE | group-add|group-remove GROUP ACCOUNT | create | grant COLLECTION ACCOUNT ACCESS | put COLLECTION ITEM LOCAL_NAME | delete COLLECTION ITEM | read COLLECTION ITEM (append --confirm REVISION to apply a change)")

func cmdFamily(c *client.Client, args []string, out *os.File) error {
	if len(args) == 0 {
		return familyUsage
	}
	action := args[0]
	if action == "read" && term.IsTerminal(int(out.Fd())) {
		return errors.New("refusing to print a secret to a terminal")
	}
	confirmed := len(args) >= 3 && args[len(args)-2] == "--confirm"
	var revision int64
	if confirmed {
		var err error
		revision, err = strconv.ParseInt(args[len(args)-1], 10, 64)
		if err != nil {
			return familyUsage
		}
		args = args[:len(args)-2]
	}
	id, entries, err := c.Open()
	if err != nil {
		return err
	}
	defer c.Logout()
	var view familyView
	if err := c.Do("GET", familyPath, nil, &view); err != nil {
		return err
	}
	if fmt.Sprintf("%x", sha256.Sum256([]byte(id.Recipient().String()))) != view.Self {
		return errors.New("household account mismatch")
	}
	if confirmed && revision != view.Revision {
		return errors.New("household changed, review status before confirming")
	}
	change := map[string]any{"revision": view.Revision, "action": action}
	switch action {
	case "status":
		if len(args) != 1 || confirmed {
			return familyUsage
		}
		return view.status(out)
	case "create":
		if len(args) != 1 {
			return familyUsage
		}
		change["collection"] = client.NewEntry().ID
	case "accept", "leave", "accept-transfer":
		if len(args) != 1 {
			return familyUsage
		}
	case "invite", "revoke", "remove", "transfer":
		if len(args) != 2 {
			return familyUsage
		}
		change["target"] = args[1]
	case "role":
		if len(args) != 3 {
			return familyUsage
		}
		change["target"], change["role"] = args[1], args[2]
	case "group-add", "group-remove":
		if len(args) != 3 || !store.ValidID(args[1]) {
			return familyUsage
		}
		change["group"], change["target"] = args[1], args[2]
	case "grant":
		if len(args) != 4 || !store.ValidID(args[1]) {
			return familyUsage
		}
		change["collection"], change["target"], change["role"] = args[1], args[2], args[3]
	case "put", "delete", "read":
		if len(args) < 3 || !store.ValidID(args[1]) || !store.ValidID(args[2]) {
			return familyUsage
		}
		collection, ok := view.Collections[args[1]]
		if !ok {
			return errors.New("collection unavailable")
		}
		change["collection"], change["item"] = args[1], args[2]
		switch action {
		case "read":
			if len(args) != 3 || confirmed {
				return familyUsage
			}
			data, ok := collection.Items[args[2]]
			if !ok {
				return errors.New("shared item unavailable")
			}
			it, err := vault.DecryptItem(data, id)
			if err != nil || it.Reprompt {
				return errors.New("cannot read shared item")
			}
			return json.NewEncoder(out).Encode(it)
		case "delete":
			if len(args) != 3 {
				return familyUsage
			}
		case "put":
			if len(args) != 4 {
				return familyUsage
			}
			if err := c.Whole(); err != nil {
				return err
			}
			e, ok := client.Find(entries, args[3])
			if !ok {
				return errors.New("personal item unavailable")
			}
			if collection.Access != "edit" {
				return errors.New("collection is read-only")
			}
			if _, ok := collection.Recipients[view.Self]; !ok {
				return errors.New("missing current recipient")
			}
			if confirmed {
				envelopes, err := familyEnvelopes(e.Item, collection.Recipients)
				if err != nil {
					return err
				}
				change["envelopes"] = envelopes
			}
		}
	default:
		return familyUsage
	}
	if !confirmed {
		if err := view.status(out); err != nil {
			return err
		}
		_, err := fmt.Fprintf(out, "Review collection access and append --confirm %d to apply %s. Anything shared may be retained by recipients.\n", view.Revision, action)
		return err
	}
	if err := c.Do("POST", familyPath, change, nil); err != nil {
		return err
	}
	if action == "create" {
		_, err = fmt.Fprintln(out, change["collection"])
	}
	return err
}
