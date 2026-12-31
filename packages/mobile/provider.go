package mobile

import (
	"encoding/json"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"keyfold/internal/vault"
)

var appID = regexp.MustCompile(`^androidapp://[0-9a-f]{64}@[a-zA-Z0-9_]+(\.[a-zA-Z0-9_]+)+$`)

func serviceMatch(service string, it vault.Item, codes bool) bool {
	if it.Kind != "login" || it.Reprompt || it.Archived || codes && it.TOTP == "" || !codes && (it.Value == "" || it.Username == "") {
		return false
	}
	target, err := url.Parse(service)
	app := appID.MatchString(service)
	if err != nil || !app && (target.Scheme != "https" || target.User != nil || target.Hostname() == "" || strings.ContainsAny(target.Host, "\\%")) {
		return false
	}
	for i, s := range it.URLs {
		rule := ""
		for _, f := range it.Fields {
			if f.Name == "keyfold:uri-match:"+strconv.Itoa(i) {
				if rule != "" {
					return false
				}
				rule = f.Value
			}
		}
		switch rule {
		case "", "0", "1":
			if app && s == service {
				return true
			}
			if !app {
				u, err := url.Parse(s)
				if err == nil && u.Scheme == "https" && u.User == nil && strings.EqualFold(u.Host, target.Host) {
					return true
				}
			}
		case "3":
			if s == service {
				return true
			}
		}
	}
	return false
}

// Candidates receives a service identifier verified by the native OS host.
// Nothing is published to a global OS index.
func (v *Vault) Candidates(service string, codes bool) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.current == nil {
		return "", errLocked
	}
	type choice struct{ ID, Name, Username string }
	results := []choice{}
	for _, r := range v.current.records {
		if it, ok := v.current.items[r.ID]; ok && serviceMatch(service, it, codes) {
			results = append(results, choice{r.ID, it.Name, it.Username})
		}
	}
	data, err := json.Marshal(results)
	return string(data), err
}

// Fill rechecks the approved account against the service at selection time.
// Return only a single password or a freshly calculated code, never a seed.
func (v *Vault) Fill(service, key string, codes bool) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.current == nil {
		return "", errLocked
	}
	it, ok := v.current.items[key]
	if !ok || !serviceMatch(service, it, codes) {
		return "", errRecord
	}
	if codes {
		code, err := vault.TOTPCode(it.TOTP, time.Now())
		if err != nil {
			return "", errRecord
		}
		return code, nil
	}
	return it.Value, nil
}
