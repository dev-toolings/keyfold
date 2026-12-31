package api

import (
	"bytes"
	"time"
)

// Each grant is a static ciphertext addressed to one existing family member.
// Only the contact can obtain it, after requesting and waiting for release.
type emergencyGrant struct {
	Owner     string    `json:"owner"`
	Contact   string    `json:"contact"`
	Status    string    `json:"status"`
	Delay     int       `json:"delay"`
	Expires   time.Time `json:"expires"`
	Available time.Time `json:"available"`
	Envelope  []byte    `json:"envelope,omitempty"`
}

const day = 24 * time.Hour

func (f *household) emergencyChange(id string, q familyChange, now time.Time) bool {
	if id == q.Target || f.Members[id] == "" || f.Members[q.Target] == "" {
		return false
	}
	if f.Directory != nil && (!f.Directory.permit(id) || !f.Directory.permit(q.Target)) {
		return false
	}
	owner, contact := id, q.Target
	switch q.Action {
	case "emergency-accept", "emergency-request", "emergency-cancel", "emergency-release":
		owner, contact = contact, owner
	}
	key := owner + ":" + contact
	g := f.Emergency[key]
	if q.Action == "emergency-invite" {
		if q.Delay < 1 || q.Delay > 30 || (g != nil && now.Before(g.Expires)) {
			return false
		}
		if f.Emergency == nil {
			f.Emergency = map[string]*emergencyGrant{}
		}
		f.Emergency[key] = &emergencyGrant{Owner: owner, Contact: contact, Delay: q.Delay, Status: "invited", Expires: now.Add(day)}
		return true
	}
	if g == nil || !now.Before(g.Expires) {
		return false
	}
	switch q.Action {
	case "emergency-accept":
		if g.Status != "invited" {
			return false
		}
		g.Status = "accepted"
		g.Expires = now.Add(day)
	case "emergency-confirm":
		if g.Status != "accepted" || len(q.Envelopes) != 1 || !bytes.HasPrefix(q.Envelopes[contact], []byte(ageHeader)) {
			return false
		}
		g.Status = "active"
		g.Expires = now.Add(90 * day)
		g.Envelope = q.Envelopes[contact]
	case "emergency-request":
		if g.Status != "active" {
			return false
		}
		g.Available = now.Add(time.Duration(g.Delay) * day)
		if !g.Available.Before(g.Expires) {
			return false
		}
		g.Status = "waiting"
	case "emergency-cancel":
		if g.Status != "waiting" {
			return false
		}
		g.Status = "active"
		g.Available = time.Time{}
	case "emergency-deny":
		if g.Status != "waiting" {
			return false
		}
		g.Status = "denied"
		g.Expires = now
		g.Envelope = nil
	case "emergency-revoke":
		g.Status = "revoked"
		g.Expires = now
		g.Envelope = nil
	case "emergency-release":
		if g.Status != "waiting" || now.Before(g.Available) {
			return false
		}
		g.Status = "released"
		if end := now.Add(day); end.Before(g.Expires) {
			g.Expires = end
		}
	default:
		return false
	}
	return true
}

func (f *household) emergencyView(id string, now time.Time) []emergencyGrant {
	list := []emergencyGrant{}
	for _, grant := range f.Emergency {
		if id != grant.Owner && id != grant.Contact {
			continue
		}
		if f.Members[grant.Owner] == "" || f.Members[grant.Contact] == "" {
			continue
		}
		if f.Directory != nil && (!f.Directory.permit(grant.Owner) || !f.Directory.permit(grant.Contact)) {
			continue
		}
		g := *grant
		if !now.Before(g.Expires) && g.Status != "revoked" && g.Status != "denied" {
			g.Status = "expired"
		}
		if id != g.Contact || g.Status != "released" {
			g.Envelope = nil
		}
		list = append(list, g)
	}
	return list
}
