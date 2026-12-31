package api

import (
	"crypto/rsa"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"keyfold/internal/store"
)

type directoryUser struct {
	ID         string `json:"id"`
	ExternalID string `json:"externalId"`
	UserName   string `json:"userName"`
	Active     bool   `json:"active"`
	Source     string `json:"source,omitempty"`
}

type directoryState struct {
	GroupIDs map[string]string        `json:"groupIds"`
	Users    map[string]directoryUser `json:"users"`
	Groups   map[string]string        `json:"groups"`
}

func newDirectory() *directoryState {
	return &directoryState{GroupIDs: map[string]string{}, Users: map[string]directoryUser{}, Groups: map[string]string{}}
}
func (d *directoryState) permit(id string) bool { u, ok := d.Users[id]; return !ok || u.Active }

func (f *household) provision(user directoryUser, now time.Time) bool {
	if user.ID == "" || user.ExternalID == "" || user.UserName == "" || f.Members[user.ID] == "owner" {
		return false
	}
	if old, ok := f.Directory.Users[user.ID]; ok && (old.ExternalID != user.ExternalID || old.Source != user.Source) {
		return false
	}
	for id, current := range f.Directory.Users {
		if id != user.ID && (current.ExternalID == user.ExternalID || strings.EqualFold(current.UserName, user.UserName)) {
			return false
		}
	}
	if !user.Active {
		if f.Members[user.ID] != "" && !f.change(user.ID, familyChange{Action: "leave"}, now) {
			return false
		}
		delete(f.Invites, user.ID)
	} else if f.Members[user.ID] == "" && f.Invites[user.ID].Status == "" {
		f.Invites[user.ID] = invitation{"pending", now.Add(24 * time.Hour)}
	}
	f.Directory.Users[user.ID] = user
	return true
}

func (f *Family) loadDirectory() (*household, []byte, error) {
	raw, err := f.primary.Family()
	if err != nil {
		return nil, nil, err
	}
	_, recipient, err := f.primary.Identity()
	if err != nil {
		return nil, nil, err
	}
	state := newHousehold(tokenHash(recipient))
	if len(raw) > 0 {
		state = &household{}
		if err = json.Unmarshal(raw, state); err != nil {
			return nil, nil, err
		}
	}
	if state.Directory == nil {
		state.Directory = newDirectory()
	}
	return state, raw, nil
}

func (f *Family) saveDirectory(state *household, raw []byte, action, target string, now time.Time) error {
	state.Revision++
	state.Events = append(state.Events, policyEvent{Actor: "directory", At: now, Action: action, Target: target})
	if len(state.Events) > 200 {
		state.Events = state.Events[len(state.Events)-200:]
	}
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	if len(data) > 16<<20 {
		return errors.New("family space full")
	}
	return f.primary.SaveFamily(raw, data)
}

// A federated token authorizes organization access only. The caller must
// already hold a normal Keyfold session for this account.
type federation struct {
	issuer, audience string
	key              *rsa.PublicKey
}

type identityClaims struct {
	jwt.RegisteredClaims
	Nonce           string `json:"nonce"`
	AuthorizedParty string `json:"azp"`
}

func (c federation) verify(token, subject string) bool {
	_, ok := c.validate(token, subject)
	return ok
}

func (c federation) validate(token, subject string) (*identityClaims, bool) {
	if c.key == nil || subject == "" || c.issuer == "" || c.audience == "" {
		return nil, false
	}
	claims := &identityClaims{}
	parsed, err := jwt.ParseWithClaims(token, claims, func(*jwt.Token) (any, error) { return c.key, nil },
		jwt.WithValidMethods([]string{"RS256"}), jwt.WithIssuer(c.issuer), jwt.WithAudience(c.audience),
		jwt.WithSubject(subject), jwt.WithExpirationRequired(), jwt.WithIssuedAt())
	return claims, err == nil && parsed.Valid && len(claims.Audience) == 1
}

func directoryConflict(err error) int {
	if errors.Is(err, store.ErrConflict) {
		return http.StatusConflict
	}
	return http.StatusInternalServerError
}
