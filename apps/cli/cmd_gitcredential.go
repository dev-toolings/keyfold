package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"slices"
	"sort"
	"strings"

	"golang.org/x/term"

	"keyfold/internal/client"
	"keyfold/internal/vault"
)

const gitCredentialUsage = "usage: kf git-credential get|store|erase"

// cmdGitCredential is the git credential helper. It returns the exit code.
func cmdGitCredential(c *client.Client, args []string, stdin io.Reader, stdout *os.File, stderr io.Writer) (int, error) {
	if len(args) != 1 || !slices.Contains([]string{"get", "store", "erase"}, args[0]) {
		fmt.Fprintln(stderr, gitCredentialUsage)
		return 2, nil
	}
	if args[0] != "get" {
		// The owner fills the vault, git does not: what it sends is dropped.
		io.Copy(io.Discard, stdin)
		return 0, nil
	}
	// Checked before anything else: no secret may reach a terminal.
	if term.IsTerminal(int(stdout.Fd())) {
		return 0, errors.New("refusing to print a secret to a terminal; pipe or redirect stdout")
	}
	asked := map[string]string{}
	lines := bufio.NewScanner(stdin)
	for lines.Scan() && lines.Text() != "" {
		if k, v, ok := strings.Cut(lines.Text(), "="); ok {
			asked[k] = v
		}
	}
	if err := lines.Err(); err != nil {
		return 0, err
	}
	protocol, host := strings.ToLower(asked["protocol"]), strings.ToLower(asked["host"])
	if protocol == "" || host == "" {
		return 0, nil
	}

	_, entries, err := c.Open()
	if err != nil {
		return 0, err
	}
	defer c.Logout()
	var matches []vault.Item
	for _, e := range entries {
		it, _ := vault.Upgrade(e.Item) // a v1 "password" item is a login
		if (it.Kind != "login" && it.Kind != "token") || it.Value == "" {
			continue
		}
		if asked["username"] != "" && it.Username != asked["username"] {
			continue
		}
		if slices.ContainsFunc(it.URLs, func(address string) bool {
			u, err := url.Parse(strings.TrimSpace(address))
			return err == nil && strings.ToLower(u.Scheme) == protocol && strings.ToLower(u.Host) == host
		}) {
			matches = append(matches, it)
		}
	}
	if len(matches) == 0 {
		return 0, nil // git asks its next helper, or the user
	}
	if len(matches) > 1 {
		names := make([]string, len(matches))
		for i, it := range matches {
			names[i] = it.Name
		}
		sort.Strings(names)
		return 0, fmt.Errorf("several items match %s://%s: %s", protocol, host, strings.Join(names, ", "))
	}
	it := matches[0]
	// A line break would end the answer early and pass the rest to git as
	// other attributes.
	if strings.ContainsAny(it.Username+it.Value, "\n\x00") {
		return 0, fmt.Errorf("item %q: its username or value holds a line break, which git cannot take", it.Name)
	}
	if it.Username != "" {
		fmt.Fprintf(stdout, "username=%s\n", it.Username)
	}
	_, err = fmt.Fprintf(stdout, "password=%s\n", it.Value)
	return 0, err
}
