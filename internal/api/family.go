package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"time"

	"keyfold/internal/store"
)

// Family links private API handlers to a single access policy. Authenticated
// callers never supply their own actor ID. Recipients change on vault rekey,
// so an unattached or changed identity cannot inherit a former member's grant.
type Family struct {
	stores   map[string]*store.Store
	primary  *store.Store
	accounts map[string]string
}

func NewFamily(primary *store.Store) *Family {
	return &Family{primary: primary, accounts: map[string]string{}, stores: map[string]*store.Store{}}
}
func (f *Family) Attach(recipient string, st *store.Store) {
	f.accounts[tokenHash(recipient)] = recipient
	f.stores[tokenHash(recipient)] = st
}

type invitation struct {
	Status  string    `json:"status"`
	Expires time.Time `json:"expires"`
}
type collection struct {
	Grants map[string]string            `json:"grants"`
	Items  map[string]map[string][]byte `json:"items"`
}
type policyEvent struct {
	At         time.Time `json:"at"`
	Actor      string    `json:"actor"`
	Action     string    `json:"action"`
	Target     string    `json:"target,omitempty"`
	Role       string    `json:"role,omitempty"`
	Collection string    `json:"collection,omitempty"`
}
type household struct {
	Emergency   map[string]*emergencyGrant `json:"emergency,omitempty"`
	Directory   *directoryState            `json:"directory,omitempty"`
	Revision    uint64                     `json:"revision"`
	Members     map[string]string          `json:"members"`
	Invites     map[string]invitation      `json:"invites"`
	Transfer    string                     `json:"transfer"`
	Collections map[string]*collection     `json:"collections"`
	Groups      map[string]map[string]bool `json:"groups"`
	Events      []policyEvent              `json:"events"`
}
type familyChange struct {
	Delay      int               `json:"delay,omitempty"`
	Code       string            `json:"code,omitempty"`
	Revision   uint64            `json:"revision"`
	Action     string            `json:"action"`
	Target     string            `json:"target"`
	Role       string            `json:"role"`
	Collection string            `json:"collection"`
	Group      string            `json:"group"`
	Item       string            `json:"item"`
	Envelopes  map[string][]byte `json:"envelopes"`
}

func newHousehold(owner string) *household {
	return &household{Members: map[string]string{owner: "owner"}, Invites: map[string]invitation{}, Collections: map[string]*collection{}, Groups: map[string]map[string]bool{}}
}

func (f *household) access(c *collection, id string) string {
	switch f.Members[id] {
	case "owner":
		return "edit"
	case "":
		return ""
	}
	access := c.Grants[id]
	if access == "deny" {
		return ""
	}
	for g, group := range f.Groups {
		if !group[id] {
			continue
		}
		switch c.Grants[g] {
		case "deny":
			return ""
		case "edit":
			access = "edit"
		case "view":
			if access == "" {
				access = "view"
			}
		}
	}
	return access
}

func (f *household) change(id string, q familyChange, now time.Time) bool {
	role := f.Members[id]
	owner := role == "owner"
	manager := owner || role == "admin"
	target := f.Members[q.Target]
	c := f.Collections[q.Collection]
	switch q.Action {
	case "emergency-invite", "emergency-accept", "emergency-confirm", "emergency-request", "emergency-cancel", "emergency-deny", "emergency-revoke", "emergency-release":
		if !f.emergencyChange(id, q, now) {
			return false
		}
	case "invite":
		old := f.Invites[q.Target]
		if !manager || target != "" || (old.Status == "pending" && now.Before(old.Expires)) {
			return false
		}
		f.Invites[q.Target] = invitation{"pending", now.Add(24 * time.Hour)}
	case "revoke":
		old := f.Invites[q.Target]
		if !manager || old.Status != "pending" {
			return false
		}
		old.Status = "revoked"
		f.Invites[q.Target] = old
	case "accept":
		old := f.Invites[id]
		if role != "" || old.Status != "pending" || !now.Before(old.Expires) {
			return false
		}
		old.Status = "accepted"
		f.Invites[id] = old
		f.Members[id] = "member"
	case "remove", "leave":
		if q.Action == "leave" {
			q.Target = id
			target = role
		} else if !manager || id == q.Target || (!owner && target != "member") {
			return false
		}
		if target == "" || target == "owner" {
			return false
		}
		if f.Transfer == q.Target {
			f.Transfer = ""
		}
		delete(f.Members, q.Target)
		for key, g := range f.Emergency {
			if g.Owner == q.Target || g.Contact == q.Target {
				delete(f.Emergency, key)
			}
		}
		delete(f.Invites, q.Target)
		for _, group := range f.Groups {
			delete(group, q.Target)
		}
		for _, c := range f.Collections {
			delete(c.Grants, q.Target)
		}
	case "transfer":
		if !owner || target == "" || id == q.Target {
			return false
		}
		f.Transfer = q.Target
	case "accept-transfer":
		if role == "" || id != f.Transfer {
			return false
		}
		for member, r := range f.Members {
			if r == "owner" {
				f.Members[member] = "member"
				for _, c := range f.Collections {
					c.Grants[member] = "edit"
				}
			}
		}
		f.Members[id] = "owner"
		f.Transfer = ""
	case "role":
		if !owner || target == "" || target == "owner" || (q.Role != "member" && q.Role != "admin") {
			return false
		}
		f.Members[q.Target] = q.Role
	case "group-add", "group-remove":
		if !owner || !store.ValidID(q.Group) || target == "" {
			return false
		}
		if f.Groups[q.Group] == nil {
			f.Groups[q.Group] = map[string]bool{}
		}
		if q.Action == "group-add" {
			f.Groups[q.Group][q.Target] = true
		} else {
			delete(f.Groups[q.Group], q.Target)
		}
	case "create":
		if !manager || !store.ValidID(q.Collection) || c != nil {
			return false
		}
		f.Collections[q.Collection] = &collection{map[string]string{}, map[string]map[string][]byte{}}
	case "grant":
		if !owner || c == nil || (target == "" && f.Groups[q.Target] == nil) || target == "owner" || (q.Role != "edit" && q.Role != "view" && q.Role != "deny" && q.Role != "inherit") {
			return false
		}
		if q.Role == "inherit" {
			delete(c.Grants, q.Target)
		} else {
			c.Grants[q.Target] = q.Role
		}
	case "put", "delete":
		if c == nil || f.access(c, id) != "edit" || !store.ValidID(q.Item) {
			return false
		}
		if q.Action == "delete" {
			delete(c.Items, q.Item)
			break
		}
		count := 0
		for member := range f.Members {
			if f.access(c, member) == "" {
				continue
			}
			count++
			if !bytes.HasPrefix(q.Envelopes[member], []byte(ageHeader)) {
				return false
			}
		}
		if count != len(q.Envelopes) {
			return false
		}
		c.Items[q.Item] = maps.Clone(q.Envelopes)
	default:
		return false
	}
	if !f.reconcileEnvelopes() {
		return false
	}
	f.Revision++
	event := policyEvent{At: now, Actor: id, Action: q.Action}
	if f.Members[q.Target] != "" || depositToken.MatchString(q.Target) || store.ValidID(q.Target) {
		event.Target = q.Target
	}
	if q.Action == "grant" || q.Action == "role" {
		event.Role = q.Role
	}
	if store.ValidID(q.Collection) {
		event.Collection = q.Collection
	}
	f.Events = append(f.Events, event)
	if len(f.Events) > 200 {
		f.Events = f.Events[len(f.Events)-200:]
	}
	return true
}

func (f *household) view(id string, accounts map[string]string, now time.Time) map[string]any {
	role := f.Members[id]
	admin := role == "owner" || role == "admin"
	members := map[string]any{}
	invites := map[string]invitation{}
	collections := map[string]any{}
	out := map[string]any{"revision": f.Revision, "self": id, "members": members, "invites": invites, "collections": collections, "transfer": ""}
	for target, invite := range f.Invites {
		if target != id && !admin {
			continue
		}
		if invite.Status == "pending" && !now.Before(invite.Expires) {
			invite.Status = "expired"
		}
		invites[target] = invite
	}
	if role == "" {
		return out
	}
	out["emergency"] = f.emergencyView(id, now)
	if admin {
		out["events"] = f.Events
		out["groups"] = f.Groups
	}
	out["transfer"] = f.Transfer
	for member, role := range f.Members {
		members[member] = map[string]string{"role": role, "recipient": accounts[member]}
	}
	for key, c := range f.Collections {
		access := f.access(c, id)
		if access == "" {
			continue
		}
		recipients := map[string]string{}
		for member := range f.Members {
			if f.access(c, member) != "" {
				recipients[member] = accounts[member]
			}
		}
		items := map[string][]byte{}
		for item, envelopes := range c.Items {
			if data := envelopes[id]; data != nil {
				items[item] = data
			}
		}
		collections[key] = map[string]any{"access": access, "recipients": recipients, "items": items, "grants": c.Grants}
	}
	return out
}

func (s *server) familyRequest(w http.ResponseWriter, r *http.Request) {
	family := s.family
	_, recipient, err := s.store.Identity()
	if err != nil {
		internalError(w, err)
		return
	}
	id := tokenHash(recipient)
	if family.accounts[id] != recipient || recipient == "" {
		fail(w, 403, "account unavailable")
		return
	}
	raw, err := family.primary.Family()
	if err != nil {
		internalError(w, err)
		return
	}
	_, primary, err := family.primary.Identity()
	if err != nil {
		internalError(w, err)
		return
	}
	f := newHousehold(tokenHash(primary))
	if len(raw) > 0 {
		f = &household{}
		if err := json.Unmarshal(raw, f); err != nil {
			internalError(w, err)
			return
		}
	}
	now := s.now()
	if f.Directory != nil && !f.Directory.permit(id) {
		fail(w, 403, "membership disabled")
		return
	}
	if r.Method == "GET" {
		writeJSON(w, 200, f.view(id, family.accounts, now))
		return
	}
	var q familyChange
	if !decode(w, r, &q) {
		return
	}
	if f.Revision != q.Revision {
		fail(w, 409, "family changed, refresh before retrying")
		return
	}
	if q.Action == "invite" && family.accounts[q.Target] == "" {
		fail(w, 400, "unknown account")
		return
	}
	if q.Action == "emergency-confirm" {
		factor, err := s.store.TOTP()
		if err != nil || !factor.Enabled || family.accounts[q.Target] == "" {
			fail(w, 403, "verification required")
			return
		}
		if status, msg := s.checkTOTP(w, r, factor.Secret, q.Code); status != 0 {
			fail(w, status, msg)
			return
		}
	}
	if !f.change(id, q, now) {
		fail(w, 403, "family change refused")
		return
	}
	data, err := json.Marshal(f)
	if err != nil {
		internalError(w, err)
		return
	}
	if len(data) > 16<<20 {
		fail(w, 413, "family space full")
		return
	}
	err = family.primary.SaveFamily(raw, data)
	if errors.Is(err, store.ErrConflict) {
		fail(w, 409, "family changed, refresh before retrying")
		return
	}
	if err != nil {
		internalError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (f *household) reconcileEnvelopes() bool {
	// Revoke future reads immediately. Never manufacture an envelope for newly
	// authorized members: an editor must explicitly republish the item.
	for _, c := range f.Collections {
		for _, envelopes := range c.Items {
			for member := range envelopes {
				if f.access(c, member) == "" {
					delete(envelopes, member)
				}
			}
			if len(envelopes) == 0 {
				return false
			}
		}
	}
	return true
}
