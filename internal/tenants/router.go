// Package tenants routes explicit HTTPS host names to independent vaults.
package tenants

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"keyfold/internal/api"
	"keyfold/internal/hosts"
	"keyfold/internal/store"
)

var label = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

func validHost(name string) bool {
	if len(name) > 253 || !strings.Contains(name, ".") || net.ParseIP(name) != nil || strings.HasSuffix(name, ".localhost") {
		return false
	}
	for _, part := range strings.Split(name, ".") {
		if !label.MatchString(part) {
			return false
		}
	}
	return true
}

// New keeps single-owner behavior unchanged without mappings. With mappings,
// each additional host must already own an initialized, distinct vault.
// Stores are locked until process exit, just like the primary server store.
func New(primary *store.Store, root string, opts api.Options, specs []string, factorKey, previousKey []byte) (http.Handler, error) {
	if err := primary.ProtectFactor(factorKey, previousKey); err != nil {
		return nil, err
	}
	if len(specs) == 0 && opts.Family != nil {
		return nil, errors.New("family mode requires additional accounts")
	}
	if len(specs) == 0 {
		return api.New(primary, opts), nil
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	roots := []string{root}
	_, recipient, err := primary.Identity()
	if err != nil {
		return nil, errors.New("initialize the primary vault before attaching accounts")
	}
	owners := map[string]bool{recipient: true}
	if opts.Family != nil {
		opts.Family.Attach(recipient, primary)
	}
	routes := map[string]http.Handler{}
	for _, spec := range specs {
		name, path, ok := strings.Cut(spec, "=")
		if !ok || !validHost(name) || routes[name] != nil || slices.Contains(opts.Hosts, name) || !filepath.IsAbs(path) {
			return nil, errors.New("expected a unique DNS host and absolute directory in -tenant")
		}
		dir, err := filepath.EvalSymlinks(path)
		if err != nil {
			return nil, err
		}
		for _, prev := range roots {
			if dir == prev || strings.HasPrefix(dir+"/", prev+"/") || strings.HasPrefix(prev+"/", dir+"/") || dir == "/" || prev == "/" {
				return nil, errors.New("account directories must not overlap")
			}
		}
		for _, f := range []string{"keyfold.db", "blobs"} {
			info, err := os.Lstat(filepath.Join(dir, f))
			if err != nil || info.Mode()&os.ModeSymlink != 0 || (f == "keyfold.db" && !info.Mode().IsRegular()) || (f == "blobs" && !info.IsDir()) {
				return nil, fmt.Errorf("%s requires an existing private vault", name)
			}
		}
		st, err := store.Open(dir)
		if err != nil {
			return nil, err
		}
		if err := st.Lock(); err != nil {
			return nil, err
		}
		_, recipient, err := st.Identity()
		if err != nil || owners[recipient] {
			return nil, fmt.Errorf("%s needs an independent owner identity", name)
		}
		if err := st.ProtectFactor(factorKey, previousKey); err != nil {
			return nil, err
		}
		factor, err := st.TOTP()
		if err != nil || !factor.Enabled {
			return nil, fmt.Errorf("enable the second factor before attaching %s", name)
		}
		owners[recipient] = true
		roots = append(roots, dir)
		if opts.Family != nil {
			opts.Family.Attach(recipient, st)
		}
		routes[name] = api.New(st, api.Options{Family: opts.Family, Hosts: []string{name}, Web: opts.Web, MaxBlob: opts.MaxBlob, ExtensionOrigin: opts.ExtensionOrigin})
	}
	base := api.New(primary, opts)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := hosts.Name(r.Host)
		if h := routes[name]; h != nil {
			h.ServeHTTP(w, r)
			return
		}
		if hosts.Loopback(name) || slices.Contains(opts.Hosts, name) {
			base.ServeHTTP(w, r)
			return
		}
		http.Error(w, "unknown vault host", http.StatusForbidden)
	}), nil
}
