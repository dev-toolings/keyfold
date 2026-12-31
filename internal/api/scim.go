package api

import (
	"crypto/subtle"
	"encoding/json"
	"maps"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
)

const scimURN = "urn:ietf:params:scim:"

type scimMember struct {
	Value string `json:"value"`
}
type scimResource struct {
	Schemas     []string     `json:"schemas,omitempty"`
	ID          string       `json:"id,omitempty"`
	ExternalID  string       `json:"externalId,omitempty"`
	Account     string       `json:"keyfoldAccount,omitempty"`
	UserName    string       `json:"userName,omitempty"`
	Active      *bool        `json:"active,omitempty"`
	DisplayName string       `json:"displayName,omitempty"`
	Members     []scimMember `json:"members,omitempty"`
}

func scimReply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/scim+json")
	w.WriteHeader(status)
	if status != 204 {
		_ = json.NewEncoder(w).Encode(v)
	}
}
func scimError(w http.ResponseWriter, code int) {
	scimReply(w, code, map[string]any{"schemas": []string{scimURN + "api:messages:2.0:Error"}, "status": strconv.Itoa(code), "detail": http.StatusText(code)})
}

func (f *household) scimResources(users bool) map[string]scimResource {
	out := map[string]scimResource{}
	if users {
		for id, user := range f.Directory.Users {
			if user.Source != "scim" {
				continue
			}
			out[id] = scimResource{Schemas: []string{scimURN + "schemas:core:2.0:User"}, ID: id, ExternalID: user.ExternalID, UserName: user.UserName, Active: &user.Active, Account: id}
		}
	} else {
		for id, name := range f.Directory.Groups {
			group := scimResource{Schemas: []string{scimURN + "schemas:core:2.0:Group"}, ID: id, DisplayName: name, ExternalID: f.Directory.GroupIDs[id]}
			for _, member := range slices.Sorted(maps.Keys(f.Groups[id])) {
				group.Members = append(group.Members, scimMember{member})
			}
			out[id] = group
		}
	}
	return out
}

func scimRead(w http.ResponseWriter, r *http.Request, resources map[string]scimResource, id string) {
	if id != "" {
		resource, ok := resources[id]
		if !ok {
			scimError(w, 404)
			return
		}
		scimReply(w, 200, resource)
		return
	}
	start, count := 1, 100
	q := r.URL.Query()
	if q.Has("filter") {
		scimError(w, 400)
		return
	}
	if q.Has("startIndex") {
		start, _ = strconv.Atoi(q.Get("startIndex"))
	}
	if q.Has("count") {
		var err error
		count, err = strconv.Atoi(q.Get("count"))
		if err != nil {
			scimError(w, 400)
			return
		}
	}
	if start < 1 || count < 0 {
		scimError(w, 400)
		return
	}
	ids := slices.Sorted(maps.Keys(resources))
	offset := min(len(ids), start-1)
	result := []scimResource{}
	for _, key := range ids[offset:min(len(ids), offset+min(count, 100))] {
		result = append(result, resources[key])
	}
	scimReply(w, 200, map[string]any{"schemas": []string{scimURN + "api:messages:2.0:ListResponse"}, "Resources": result, "startIndex": start, "itemsPerPage": len(result), "totalResults": len(ids)})
}

func (s *server) scim(w http.ResponseWriter, r *http.Request) {
	expected := os.Getenv("KEYFOLD_SCIM_TOKEN_SHA256")
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || len(token) < 32 || !depositToken.MatchString(expected) || subtle.ConstantTimeCompare([]byte(tokenHash(token)), []byte(expected)) != 1 {
		scimError(w, 401)
		return
	}
	_, recipient, err := s.store.Identity()
	if err != nil || s.store != s.family.primary || tokenHash(recipient) != os.Getenv("KEYFOLD_SCIM_OWNER") {
		scimError(w, 403)
		return
	}
	kind, id := r.PathValue("kind"), r.PathValue("resource")
	if kind != "Users" && kind != "Groups" {
		scimError(w, 404)
		return
	}
	state, raw, err := s.family.loadDirectory()
	if err != nil {
		scimError(w, 500)
		return
	}
	users := kind == "Users"
	resources := state.scimResources(users)
	if r.Method == "GET" {
		scimRead(w, r, resources, id)
		return
	}
	creating, deleting := r.Method == "POST", r.Method == "DELETE"
	if (!creating && !deleting && r.Method != "PUT") || creating != (id == "") {
		scimError(w, 405)
		return
	}
	var input scimResource
	if !deleting {
		dec := json.NewDecoder(r.Body)
		if dec.Decode(&input) != nil || input.ExternalID == "" {
			scimError(w, 400)
			return
		}
	}
	if creating {
		if users {
			id = input.Account
		} else {
			id = tokenHash("scim-group:" + input.ExternalID)[:32]
		}
	}
	prior, exists := resources[id]
	if !creating && !exists {
		if deleting {
			scimReply(w, 204, nil)
		} else {
			scimError(w, 404)
		}
		return
	}
	if exists && !deleting && prior.ExternalID != input.ExternalID {
		scimError(w, 409)
		return
	}
	deactivate := false
	if users {
		if s.family.stores[id] == nil || (!deleting && (input.Active == nil || input.UserName == "" || (input.Account != "" && input.Account != id))) {
			scimError(w, 400)
			return
		}
		if deleting {
			input = prior
			active := false
			input.Active = &active
		}
		user := directoryUser{id, input.ExternalID, input.UserName, *input.Active, "scim"}
		if !state.provision(user, s.now()) {
			scimError(w, 409)
			return
		}
		deactivate = !user.Active
	} else if deleting {
		delete(state.Directory.Groups, id)
		delete(state.Directory.GroupIDs, id)
		delete(state.Groups, id)
		for _, c := range state.Collections {
			delete(c.Grants, id)
		}
	} else {
		if input.DisplayName == "" || (!exists && state.Groups[id] != nil) {
			scimError(w, 409)
			return
		}
		members := map[string]bool{}
		for _, m := range input.Members {
			if !state.Directory.Users[m.Value].Active || state.Members[m.Value] == "" {
				scimError(w, 400)
				return
			}
			members[m.Value] = true
		}
		state.Directory.Groups[id] = input.DisplayName
		state.Directory.GroupIDs[id] = input.ExternalID
		state.Groups[id] = members
	}
	if !state.reconcileEnvelopes() {
		scimError(w, 409)
		return
	}
	if err = s.family.saveDirectory(state, raw, "scim-"+r.Method+"-"+kind, id, s.now()); err != nil {
		scimError(w, directoryConflict(err))
		return
	}
	if deactivate {
		if err = s.family.stores[id].EndSessions(); err != nil {
			scimError(w, 500)
			return
		}
	}
	if deleting {
		scimReply(w, 204, nil)
		return
	}
	status := 200
	if creating && !exists {
		status = 201
	}
	scimReply(w, status, state.scimResources(users)[id])
}
