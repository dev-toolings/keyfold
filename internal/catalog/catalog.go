// Package catalog compares provider definitions with an owner's explicit
// approval. A discovered definition alone never grants an operation.
package catalog

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path"
	"slices"
	"strings"

	"keyfold/internal/access"
)

type Snapshot struct {
	Bindings map[string]string `json:"bindings"`
	Tools    map[string]string `json:"tools"`
}
type State map[string]Snapshot

type Status struct {
	Service  string   `json:"service"`
	Version  string   `json:"version"`
	Protocol string   `json:"protocol"`
	Status   string   `json:"status"`
	Added    []string `json:"added"`
	Changed  []string `json:"changed"`
	Removed  []string `json:"removed"`
	Blocked  []string `json:"blocked"`
}
type Report struct {
	Revision string   `json:"revision"`
	Services []Status `json:"services"`
}

func Digest(x any) string {
	raw, err := json.Marshal(x)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// Group returns one connection per service. Never combine credentials,
// origins, spec paths or discovery modes behind the same alias.
func Group(p access.Profile) (map[string][]access.Rule, error) {
	groups := map[string][]access.Rule{}
	invalid := errors.New("inconsistent or invalid catalog binding")
	for _, r := range p.Rules {
		if r.Public && r.Kind != "api" && r.Kind != "mcp" {
			return nil, invalid
		}
		if r.Catalog == "" {
			if r.Member != "" || r.SpecPath != "" {
				return nil, invalid
			}
			continue
		}
		switch r.Catalog {
		case "mcp":
			if r.Kind != "mcp" || r.SpecPath != "" || r.Member != "" {
				return nil, invalid
			}
		case "opentrack", "encephalon":
			if r.Kind != "mcp" || r.Tool != "execute" || r.SpecPath != "" || r.Member == "" {
				return nil, invalid
			}
		case "openapi":
			if r.Kind != "api" || r.GitHub != nil || !strings.HasPrefix(r.SpecPath, "/") || path.Clean(r.SpecPath) != r.SpecPath || strings.ContainsAny(r.SpecPath, "?#%\\") {
				return nil, invalid
			}
			if r.Member != "" && !matchesPath(r.Member, r.Path) {
				return nil, invalid
			}
		default:
			return nil, invalid
		}
		if group := groups[r.Service]; len(group) > 0 {
			a := group[0]
			if a.Origin != r.Origin || a.Ref != r.Ref || a.Public != r.Public || a.Header != r.Header || a.Prefix != r.Prefix || a.SpecPath != r.SpecPath || a.Catalog != r.Catalog {
				return nil, invalid
			}
		}
		groups[r.Service] = append(groups[r.Service], r)
	}
	return groups, nil
}

func matchesPath(pattern, actual string) bool {
	a, b := strings.Split(pattern, "/"), strings.Split(actual, "/")
	if len(a) != len(b) {
		return false
	}
	for i, s := range a {
		if s != b[i] && !(len(s) > 2 && s[0] == '{' && s[len(s)-1] == '}' && b[i] != "") {
			return false
		}
	}
	return true
}

func required(r access.Rule) []string {
	switch r.Catalog {
	case "openapi":
		target := r.Path
		if r.Member != "" {
			target = r.Member
		}
		return []string{r.Method + " " + target}
	case "opentrack", "encephalon":
		return []string{"execute", "search", "code:" + r.Member}
	default:
		return []string{r.Tool}
	}
}

func Observe(rules []access.Rule, tools map[string]string) Snapshot {
	s := Snapshot{Tools: tools, Bindings: map[string]string{}}
	for _, r := range rules {
		s.Bindings[r.Name] = Digest(r)
	}
	return s
}

func (s Snapshot) Allows(r access.Rule, approved Snapshot) bool {
	if s.Bindings[r.Name] == "" || s.Bindings[r.Name] != approved.Bindings[r.Name] {
		return false
	}
	for _, name := range required(r) {
		if s.Tools[name] == "" || s.Tools[name] != approved.Tools[name] {
			return false
		}
	}
	return true
}

func Compare(rules []access.Rule, s, approved Snapshot) Status {
	d := Status{Service: rules[0].Service, Status: "ready", Added: []string{}, Changed: []string{}, Removed: []string{}, Blocked: []string{}}
	for _, r := range rules {
		if !s.Allows(r, approved) {
			d.Blocked = append(d.Blocked, r.Name)
		}
	}
	if s.Tools == nil {
		d.Status = "unavailable"
		return d
	}
	for name, h := range s.Tools {
		if prior, ok := approved.Tools[name]; !ok {
			d.Added = append(d.Added, name)
		} else if prior != h {
			d.Changed = append(d.Changed, name)
		}
	}
	for name := range approved.Tools {
		if _, ok := s.Tools[name]; !ok {
			d.Removed = append(d.Removed, name)
		}
	}
	for _, a := range [][]string{d.Added, d.Changed, d.Removed, d.Blocked} {
		slices.Sort(a)
	}
	if len(d.Blocked)+len(d.Added)+len(d.Changed)+len(d.Removed) > 0 {
		d.Status = "pending"
	}
	return d
}
