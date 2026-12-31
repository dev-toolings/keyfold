package api

import (
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"

	"keyfold/internal/store"
)

var extensionPattern = regexp.MustCompile(`^(chrome-extension://[a-p]{32}|(moz-extension|safari-web-extension)://[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12})$`)

func ValidExtensionOrigin(origin string) bool { return extensionPattern.MatchString(origin) }

func extensionRoute(method, path string) bool {
	switch method {
	case "GET":
		return path == "/api/v1/status" || path == "/api/v1/identity" || path == "/api/v1/items"
	case "POST":
		return path == "/api/v1/challenge" || path == "/api/v1/session" || path == "/api/v1/lock"
	case "PUT":
		id, ok := strings.CutPrefix(path, "/api/v1/items/")
		return ok && store.ValidID(id)
	}
	return false
}

// Only the registered extension can pass the cross-origin guard. Never
// accept ambient browser credentials on this separate bearer-only path.
func (s *server) extensionAccess(next http.Handler) http.Handler {
	ordinary := http.NewCrossOriginProtection().Handler(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if !strings.HasPrefix(origin, "chrome-extension://") && !strings.HasPrefix(origin, "moz-extension://") && !strings.HasPrefix(origin, "safari-web-extension://") {
			ordinary.ServeHTTP(w, r)
			return
		}
		method := r.Method
		if method == "OPTIONS" {
			method = r.Header.Get("Access-Control-Request-Method")
		}
		if origin != s.extensionOrigin || len(r.Header.Values("Origin")) != 1 || r.Header.Get("Cookie") != "" || !extensionRoute(method, r.URL.Path) {
			fail(w, http.StatusForbidden, "extension request not allowed")
			return
		}
		h := w.Header()
		h.Add("Vary", "Origin")
		h.Set("Access-Control-Allow-Origin", origin)
		if r.Method == "OPTIONS" {
			h.Set("Access-Control-Allow-Methods", method)
			h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Keyfold-CSRF, X-TOTP-Code, If-Match, If-None-Match")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Additional egress is operator opt-in, limited to known providers. Never
// concatenate an environment value into the content security policy.
func aliasPolicy() ([]string, string) {
	allowed := strings.Split(os.Getenv("KEYFOLD_ALIAS_PROVIDERS"), ",")
	var providers []string
	var extra string
	for _, p := range []struct{ name, origin string }{{"simplelogin", "https://app.simplelogin.io"}, {"addy", "https://app.addy.io"}} {
		if slices.Contains(allowed, p.name) {
			providers = append(providers, p.name)
			extra += " " + p.origin
		}
	}
	return providers, strings.Replace(contentSecurityPolicy, "connect-src 'self'", "connect-src 'self'"+extra, 1)
}
