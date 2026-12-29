package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"

	"keyfold/internal/access"
	"keyfold/internal/agent"
	"keyfold/internal/client"
	"keyfold/internal/mcp"
)

var errProjectUsage = errors.New("usage: kf project init | link ITEM KEY | status | unlink KEY | serve | run -- command [args]")

func cmdProject(c *client.Client, args []string, in io.Reader, out, stderr io.Writer) (int, error) {
	if len(args) == 0 {
		return 2, errProjectUsage
	}
	if os.Getenv(access.SocketEnv) != "" {
		return 1, errors.New("project configuration requires an owner terminal")
	}
	dir, err := os.Getwd()
	if err != nil {
		return 1, err
	}
	p, err := scanProject(dir, c.Base)
	if err != nil {
		return 1, err
	}
	action, args := args[0], args[1:]
	switch action {
	case "init":
		if len(args) != 0 {
			return 2, errProjectUsage
		}
		if len(p.targets) == 0 {
			return 1, errNoLocalEnv
		}
		if len(p.Variables) == 0 {
			return 1, errors.New("no credential variables detected in .env.example, Symfony services or Compose")
		}
		link, err := p.link(c.Base)
		if err != nil {
			return 1, err
		}
		fmt.Fprintf(stderr, "%s (%d variables). Open this link in your trusted browser. No permissions have been granted.\n", p.Name, len(p.Variables))
		fmt.Fprintln(out, link)
		return 0, nil
	case "link":
		return 0, p.linkItems(c, args, out)
	case "unlink":
		if len(args) != 1 {
			return 2, errProjectUsage
		}
		return 0, p.unlink(args[0], out)
	case "status", "serve", "run":
		if action == "run" && (len(args) < 2 || args[0] != "--") || action != "run" && len(args) != 0 {
			return 2, errProjectUsage
		}
		path, profile, err := p.profile()
		if err != nil {
			return 1, err
		}
		if action == "status" {
			fmt.Fprintf(out, "%s (%d variables, %d bindings)\n", p.Name, len(p.Variables), len(profile.Rules))
			for _, r := range profile.Rules {
				fmt.Fprintf(out, "%s  %q -> %q  %s\n", r.Name, r.Item, r.LocalEnv, r.Key)
			}
			return 0, nil
		}
		if len(profile.Rules) == 0 {
			return 1, errors.New("no bindings for this project and server, start with kf project init")
		}
		for _, r := range profile.Rules {
			if !p.hasTarget(r.Key, r.LocalEnv) {
				return 1, fmt.Errorf("destination changed for %s, unlink it and run kf project init again", r.Key)
			}
		}
		if action == "run" {
			return cmdBroker(c.Base, append([]string{"run", "-profile", path}, args...), in, out, stderr)
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return serveBroker(ctx, c.Base, path, nil, in, out, stderr, true)
	}
	return 2, errProjectUsage
}

func (p projectScan) destination(key string) string {
	for _, v := range p.Variables {
		if v.Key == key {
			return filepath.Join(p.root, v.File)
		}
	}
	return ""
}

// A binding stays pinned to its chosen file. Never substitute another
// variant when the selected file disappears.
func (p projectScan) hasTarget(key, path string) bool {
	if p.unavailable[key] {
		return false
	}
	dir := "."
	for _, v := range p.Variables {
		if v.Key == key {
			dir = filepath.Dir(v.File)
			break
		}
	}
	return slices.ContainsFunc(p.targets[dir], func(file string) bool {
		return filepath.Join(p.root, file) == path
	})
}

func localRule(item, key, path string) access.Rule {
	return access.Rule{
		Operation: access.Operation{Name: "env." + key, Service: "project", Kind: "deliver", Approval: true},
		LocalEnv:  path, Item: item, Key: key,
	}
}

func (p projectScan) profile() (string, access.Profile, error) {
	empty := access.Profile{Name: "local-" + p.id, TTLSeconds: 1200, MaxCalls: 20}
	path, err := agent.ProjectProfilePath(p.id, false)
	if errors.Is(err, os.ErrNotExist) {
		return "", empty, nil
	}
	if err != nil {
		return "", empty, err
	}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", empty, nil
	}
	invalid := errors.New("invalid or unsafe private project profile")
	if err != nil || info.Mode() != 0600 {
		return "", empty, invalid
	}
	profile, err := readProfile(path)
	if err != nil || profile.Name != empty.Name || profile.TTLSeconds != empty.TTLSeconds || profile.MaxCalls != empty.MaxCalls || profile.Budget != 0 || len(profile.Rules) == 0 {
		return "", empty, invalid
	}
	seen := map[string]bool{}
	for _, r := range profile.Rules {
		if seen[r.Key] || !reflect.DeepEqual(r, localRule(r.Item, r.Key, r.LocalEnv)) ||
			filepath.Dir(r.LocalEnv) != p.root && filepath.Dir(r.LocalEnv) != filepath.Join(p.root, "@docker/local") {
			return "", empty, invalid
		}
		seen[r.Key] = true
	}
	return path, profile, nil
}

func (p projectScan) save(profile access.Profile) error {
	data, err := json.Marshal(profile)
	if err != nil || len(data) > 256<<10 {
		return errors.New("project profile too large")
	}
	path, err := agent.ProjectProfilePath(p.id, true)
	if err != nil {
		return err
	}
	return writePrivate(path, data)
}

// A browser selection contains only record IDs and variable names. Recheck
// the checkout, vault and current declarations on the trusted owner side.
func (p projectScan) linkItems(c *client.Client, args []string, out io.Writer) error {
	byID := len(args) > 0 && args[0] == "-scan"
	if byID {
		if len(args) < 2 || args[1] != p.Revision {
			return errors.New("project, server or variables changed, run kf project init again")
		}
		args = args[2:]
	}
	if len(args) < 2 || len(args)%2 != 0 || len(args) > 256 {
		return errProjectUsage
	}
	_, profile, err := p.profile()
	if err != nil {
		return err
	}
	for i := 1; i < len(args); i += 2 {
		dst := p.destination(args[i])
		if dst == "" {
			return errors.New("variable was not detected in this project")
		}
		if err := mcp.CheckLocalTarget(dst); err != nil {
			return err
		}
		if !byID {
			dir, err := filepath.Rel(p.root, filepath.Dir(dst))
			if err != nil || len(p.targets[dir]) != 1 {
				return errors.New("multiple destinations, run kf init to select one")
			}
		}
	}
	_, entries, err := c.Open()
	if err != nil {
		return err
	}
	defer c.Logout()
	if err := c.Whole(); err != nil {
		return err
	}
	seen := map[string]bool{}
	for i := 0; i < len(args); i += 2 {
		item, key := args[i], args[i+1]
		if byID {
			j := slices.IndexFunc(entries, func(e client.Entry) bool { return e.ID == item })
			if j < 0 {
				return errors.New("selected item unavailable, reopen the project in Keyfold")
			}
			item = entries[j].Item.Name
		}
		if seen[key] {
			return errors.New("duplicate variable in selection")
		}
		seen[key] = true
		if err := mcp.CheckLocalItem(entries, key, item); err != nil {
			return err
		}
		r := localRule(item, key, p.destination(key))
		if err := mcp.ValidateDelivery(r); err != nil {
			return err
		}
		j := slices.IndexFunc(profile.Rules, func(existing access.Rule) bool { return existing.Key == key })
		if j >= 0 {
			if !reflect.DeepEqual(profile.Rules[j], r) {
				return fmt.Errorf("binding exists for %s, unlink it first", key)
			}
			continue
		}
		profile.Rules = append(profile.Rules, r)
	}
	slices.SortFunc(profile.Rules, func(a, b access.Rule) int { return strings.Compare(a.Key, b.Key) })
	if err := p.save(profile); err != nil {
		return err
	}
	for _, r := range profile.Rules {
		if seen[r.Key] {
			fmt.Fprintf(out, "%s  %q -> %q  %s\n", r.Name, r.Item, r.LocalEnv, r.Key)
		}
	}
	fmt.Fprintln(out, "Profile saved. Each delivery requires approval. Start with kf project serve or kf project run -- command.")
	return nil
}

func (p projectScan) unlink(key string, out io.Writer) error {
	path, profile, err := p.profile()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(profile.Rules, func(r access.Rule) bool { return r.Key == key })
	if i < 0 {
		return errors.New("variable is not linked")
	}
	profile.Rules = slices.Delete(profile.Rules, i, i+1)
	if len(profile.Rules) == 0 {
		err = os.Remove(path)
	} else {
		err = p.save(profile)
	}
	if err == nil {
		fmt.Fprintln(out, "Binding removed. Any previously delivered value stays in the destination.")
	}
	return err
}
