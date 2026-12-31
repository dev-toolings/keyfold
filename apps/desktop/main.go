// Keyfold desktop launches an isolated system browser profile per account.
// No browser flags, commands, profiles or native bindings come from the web.
package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

const usage = "usage: keyfold-desktop add NAME https://vault.example.test | list | open NAME | detach NAME"

var alias = regexp.MustCompile("^[a-z][a-z0-9-]{0,31}$")
var invalid = errors.New("use a lowercase account name and a private HTTPS origin")

type account struct{ Origin, Profile string }

func origin(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || strings.ContainsAny(u.Host, "*%\\") || strings.TrimSuffix(raw, "/") != "https://"+u.Host {
		return "", invalid
	}
	return "https://" + strings.ToLower(u.Host), nil
}
func privateDir(path string) error {
	if err := os.MkdirAll(path, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || (runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0) {
		return errors.New("desktop storage must be a private directory")
	}
	return nil
}
func resolve(root, name, raw string) (account, error) {
	if !alias.MatchString(name) {
		return account{}, invalid
	}
	server, err := origin(raw)
	if err != nil {
		return account{}, err
	}
	key := sha256.Sum256([]byte(name + "\x00" + server))
	dir := filepath.Join(root, fmt.Sprintf("profile-%x", key))
	if err := privateDir(dir); err != nil {
		return account{}, err
	}
	return account{Origin: server, Profile: dir}, nil
}

func add(root, name, raw string) (account, error) {
	if !alias.MatchString(name) {
		return account{}, invalid
	}
	if _, err := origin(raw); err != nil {
		return account{}, err
	}
	f, err := os.OpenFile(filepath.Join(root, "account-"+name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return account{}, errors.New("account already exists or storage unavailable")
	}
	a, err := resolve(root, name, raw)
	if err == nil {
		_, err = f.WriteString(a.Origin)
	}
	if err = errors.Join(err, f.Close()); err != nil {
		os.Remove(f.Name())
		return account{}, err
	}
	return a, nil
}
func load(root, name string) (account, error) {
	if !alias.MatchString(name) {
		return account{}, invalid
	}
	path := filepath.Join(root, "account-"+name)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 4096 {
		return account{}, errors.New("no valid account with that name")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return account{}, err
	}
	return resolve(root, name, string(data))
}
func detach(root, name string) error {
	if !alias.MatchString(name) {
		return invalid
	}
	return os.Remove(filepath.Join(root, "account-"+name))
}
func (a account) args() []string {
	return []string{"--user-data-dir=" + a.Profile, "--app=" + a.Origin + "/personal/unlock"}
}
func browser() (string, error) {
	var paths []string
	switch runtime.GOOS {
	case "windows":
		for _, dir := range []string{"ProgramFiles(x86)", "ProgramFiles"} {
			if p := os.Getenv(dir); filepath.IsAbs(p) {
				paths = append(paths, filepath.Join(p, "Microsoft", "Edge", "Application", "msedge.exe"))
			}
		}
	case "darwin":
		paths = []string{"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome", "/Applications/Chromium.app/Contents/MacOS/Chromium"}
	case "linux":
		paths = []string{"/usr/bin/google-chrome-stable", "/usr/bin/google-chrome", "/usr/bin/chromium", "/usr/bin/chromium-browser"}
	}
	for _, p := range paths {
		if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() {
			return p, nil
		}
	}
	return "", errors.New("install a supported system browser first")
}
func run(args []string) error {
	config, err := os.UserConfigDir()
	if err != nil || !filepath.IsAbs(config) {
		return errors.New("private account storage unavailable")
	}
	root := filepath.Join(config, "KeyfoldDesktop")
	if err := privateDir(root); err != nil {
		return err
	}
	switch {
	case len(args) == 3 && args[0] == "add":
		if _, err := add(root, args[1], args[2]); err != nil {
			return err
		}
		fmt.Println("Account added. Open it with keyfold-desktop open", args[1])
	case len(args) == 1 && args[0] == "list":
		files, err := os.ReadDir(root)
		if err != nil {
			return err
		}
		for _, file := range files {
			name, ok := strings.CutPrefix(file.Name(), "account-")
			if !ok {
				continue
			}
			a, err := load(root, name)
			if err != nil {
				return err
			}
			fmt.Printf("%s  %s\n", name, a.Origin)
		}
	case len(args) == 2 && args[0] == "open":
		a, err := load(root, args[1])
		if err != nil {
			return err
		}
		path, err := browser()
		if err != nil {
			return err
		}
		cmd := exec.Command(path, a.args()...)
		if err := cmd.Start(); err != nil {
			return err
		}
		return cmd.Process.Release()
	case len(args) == 2 && args[0] == "detach":
		if err := detach(root, args[1]); err != nil {
			return err
		}
		fmt.Println("Shortcut detached. Profile and pending changes retained. Sign out in the app to remove local access.")
	default:
		return errors.New(usage)
	}
	return nil
}
func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
