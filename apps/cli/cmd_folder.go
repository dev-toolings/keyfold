package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/term"

	"keyfold/internal/access"
	"keyfold/internal/agent"
	"keyfold/internal/client"
	"keyfold/internal/mcp"
)

var (
	folderKey     = regexp.MustCompile("^[A-Z][A-Z0-9_]{0,95}$")
	itemSeparator = regexp.MustCompile("[^A-Z0-9]+")
)

func initFolder(c *client.Client, in *os.File, password func(string) (string, error), totp bool, out io.Writer) error {
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	p, err := scanFolder(dir, c.Base)
	if err != nil {
		return err
	}
	if len(p.targets) == 0 {
		return errNoLocalEnv
	}
	terminal, ok := out.(*os.File)
	if in == nil || !term.IsTerminal(int(in.Fd())) || !ok || !term.IsTerminal(int(terminal.Fd())) {
		return errors.New("run kf init in a trusted owner terminal to approve local deliveries")
	}
	socket, err := agent.FolderSocket(c.Base)
	if err != nil {
		return err
	}
	if current, err := folderSession(socket); err == nil {
		return fmt.Errorf("this folder already has a session: kf agent permissions or kf agent revoke %s", current.ID)
	}
	_, profile, err := p.profile()
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Keyfold %q\nFolder %+q\n", c.Base, p.root)
	input := bufio.NewScanner(in)
	variables, err := p.chooseVariables(input, out, profile)
	if err != nil {
		return err
	}
	for _, v := range variables {
		if err := mcp.CheckLocalTarget(filepath.Join(p.root, v.File)); err != nil {
			return fmt.Errorf("%s: %w", v.File, err)
		}
	}
	_, entries, err := c.Open()
	if errors.Is(err, agent.ErrNoAgent) {
		id, err := unlockIdentity(c, password, totp)
		if err != nil {
			return err
		}
		entries, err = c.OpenOnce(id)
		if err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	c.Logout()
	if err := c.Whole(); err != nil {
		return err
	}
	setup, err := p.confirmFolder(input, out, profile, variables, entries)
	if err != nil {
		return err
	}
	_, current, err := p.profile()
	if err != nil || !reflect.DeepEqual(current, profile) {
		return errors.New("project bindings changed, run kf init again")
	}
	for _, g := range setup.Grants {
		if err := mcp.CheckLocalTarget(g.Rule.LocalEnv); err != nil {
			return err
		}
		if !slices.ContainsFunc(profile.Rules, func(r access.Rule) bool { return r.Key == g.Rule.Key }) {
			profile.Rules = append(profile.Rules, g.Rule)
		}
	}
	if err := p.save(profile); err != nil {
		return err
	}
	id, err := startFolder(c.Base, setup)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Ready for 20 minutes. One use per variable. Session %s. You can close this terminal.\n", id)
	fmt.Fprintln(out, "Run kf agent revoke here to cancel. A client running kf mcp -agent here can now request delivery.")
	fmt.Fprintln(out, "The agent can also use these CLI commands.")
	for _, g := range setup.Grants {
		fmt.Fprintf(out, "kf agent deliver %s\n", g.Rule.Key)
	}
	return nil
}

func (p projectScan) chooseVariables(in *bufio.Scanner, out io.Writer, profile access.Profile) ([]projectVariable, error) {
	for i, v := range p.Variables {
		fmt.Fprintf(out, "  %d  %s  %s\n", i+1, v.Key, strings.Join(p.targets[filepath.Dir(v.File)], ", "))
	}
	if len(profile.Rules) > 0 {
		fmt.Fprint(out, "Linked:")
		for _, r := range profile.Rules {
			fmt.Fprintf(out, " %s", r.Key)
		}
		fmt.Fprintln(out)
	}
	fmt.Fprint(out, "Choose variable names or numbers, separated by spaces: ")
	if !in.Scan() {
		return nil, errors.New("no selection")
	}
	names := strings.Fields(strings.ReplaceAll(in.Text(), ",", " "))
	if len(names) == 0 || len(names) > 20 {
		return nil, errors.New("select 1 to 20 variables")
	}
	var selected []projectVariable
	seen := map[string]bool{}
	chosen := map[string]string{}
	for _, key := range names {
		if n, err := strconv.Atoi(key); err == nil && n > 0 && n <= len(p.Variables) {
			key = p.Variables[n-1].Key
		}
		if !folderKey.MatchString(key) || publicName.MatchString(key) || seen[key] {
			return nil, errors.New("use distinct uppercase variable names, excluding public variables")
		}
		seen[key] = true
		if p.unavailable[key] {
			return nil, fmt.Errorf("%s has no existing private destination", key)
		}
		v := projectVariable{Key: key, File: ".env"}
		for _, candidate := range p.Variables {
			if candidate.Key == key {
				v = candidate
				break
			}
			if slices.Contains(candidate.Runtime, key) {
				return nil, fmt.Errorf("Compose supplies %s from %s, select the source variable", key, candidate.Key)
			}
		}
		dir := filepath.Dir(v.File)
		files := p.targets[dir]
		if len(files) == 0 {
			return nil, errNoLocalEnv
		}
		link := slices.IndexFunc(profile.Rules, func(r access.Rule) bool { return r.Key == key })
		if link >= 0 {
			v.File, _ = filepath.Rel(p.root, profile.Rules[link].LocalEnv)
			if !slices.Contains(files, v.File) {
				return nil, fmt.Errorf("saved destination unavailable, run kf project unlink %s before changing it", key)
			}
		} else if len(files) == 1 {
			v.File = files[0]
		} else {
			if chosen[dir] == "" {
				for i, file := range files {
					fmt.Fprintf(out, "  %d  %s\n", i+1, file)
				}
				fmt.Fprint(out, "Choose the destination number for unlinked variables in this directory: ")
				if !in.Scan() {
					return nil, errors.New("no file selected")
				}
				n, err := strconv.Atoi(strings.TrimSpace(in.Text()))
				if err != nil || n < 1 || n > len(files) {
					return nil, errors.New("invalid file selection")
				}
				chosen[dir] = files[n-1]
			}
			v.File = chosen[dir]
		}
		selected = append(selected, v)
	}
	return selected, nil
}

// Match exact variable names and service.dev or service.local. A suggestion
// is only a default in the owner prompt, never permission to write.
func (p projectScan) suggestItem(entries []client.Entry, v projectVariable) string {
	match := ""
	for _, e := range entries {
		item := e.Item
		if item.Project != "" && !strings.EqualFold(item.Project, p.Name) {
			continue
		}
		name := itemSeparator.ReplaceAllString(strings.ToUpper(item.Name), "_")
		name = strings.TrimSuffix(strings.TrimSuffix(name, "_DEV"), "_LOCAL")
		for _, key := range append([]string{v.Key}, v.Runtime...) {
			if name != key && name != strings.TrimSuffix(key, "_API_KEY") && name != strings.TrimSuffix(key, "_SECRET_KEY") {
				continue
			}
			if mcp.CheckLocalItem([]client.Entry{e}, v.Key, item.Name) == nil {
				if match != "" {
					return ""
				}
				match = item.Name
			}
			break
		}
	}
	return match
}

func (p projectScan) confirmFolder(in *bufio.Scanner, out io.Writer, profile access.Profile, variables []projectVariable, entries []client.Entry) (folderSetup, error) {
	setup := folderSetup{Revision: p.Revision}
	for _, v := range variables {
		dst := filepath.Join(p.root, v.File)
		link := slices.IndexFunc(profile.Rules, func(r access.Rule) bool { return r.Key == v.Key })
		var item string
		if link >= 0 {
			r := profile.Rules[link]
			if r.LocalEnv != dst {
				return folderSetup{}, fmt.Errorf("destination changed, run kf project unlink %s first", v.Key)
			}
			item = r.Item
		} else {
			suggestion := p.suggestItem(entries, v)
			fmt.Fprintf(out, "Vault item name for %s (never paste a value)", v.Key)
			if suggestion != "" {
				fmt.Fprintf(out, " [%+q]", suggestion)
			}
			fmt.Fprint(out, ": ")
			if !in.Scan() {
				return folderSetup{}, errors.New("no item selected")
			}
			item = strings.TrimSpace(in.Text())
			if item == "" {
				item = suggestion
			}
		}
		r := localRule(item, v.Key, dst)
		if err := mcp.CheckLocalItem(entries, v.Key, item); err != nil {
			return folderSetup{}, err
		}
		if err := mcp.ValidateDelivery(r); err != nil {
			return folderSetup{}, err
		}
		e, _ := client.Find(entries, item)
		setup.Grants = append(setup.Grants, folderGrant{Rule: r, Value: e.Item.Value, History: e.Item.History})
	}
	fmt.Fprintln(out, "Keep the agent isolated from these files and the application that loads them.")
	for _, g := range setup.Grants {
		fmt.Fprintf(out, "  %+q -> %+q  %s\n", g.Rule.Item, g.Rule.LocalEnv, g.Rule.Key)
	}
	fmt.Fprint(out, "Remember these links and authorize one write each with the selected values for up to 20 minutes? [y/N] ")
	if !in.Scan() || !slices.Contains([]string{"y", "yes", "o", "oui"}, strings.ToLower(strings.TrimSpace(in.Text()))) {
		return folderSetup{}, errors.New("cancelled, no delivery authorized")
	}
	return setup, nil
}
