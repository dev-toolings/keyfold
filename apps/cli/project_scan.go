package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/sys/unix"
	"keyfold/internal/agent"
	"keyfold/internal/catalog"
	"keyfold/internal/hosts"
	"keyfold/internal/mcp"
)

// Only the public part of a scan may travel in the browser fragment.
// Local file paths are reconstructed by the CLI from a fresh scan.
type projectScan struct {
	Name        string            `json:"name"`
	Revision    string            `json:"revision"`
	Variables   []projectVariable `json:"variables"`
	root, id    string
	targets     map[string][]string // relative files per declared directory, kept on the owner side
	unavailable map[string]bool     // never redirect a missing Compose target to the root
}

type projectVariable struct {
	Key     string   `json:"key"`
	File    string   `json:"file"`
	Runtime []string `json:"runtime,omitempty"`
}

var (
	errNoLocalEnv = errors.New("no existing private .env or .env.* file available here (mode 0600, no templates or links)")
	projectLabel  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,62}$`)
	exampleKey    = regexp.MustCompile(`^(?:export[ \t]+)?([A-Z][A-Z0-9_]{0,95})[ \t]*=`)
	symfonyKey    = regexp.MustCompile(`%env\((?:[^()%\s]*:)?([A-Z][A-Z0-9_]{0,95})\)%`)
	composeKey    = regexp.MustCompile(`^([A-Z][A-Z0-9_]{0,95}):[ \t]*["']?\$\{([A-Z][A-Z0-9_]{0,95})(?:[:?+-]|\})`)
	secretName    = regexp.MustCompile(`(?:^|_)(?:KEY|SECRET|TOKEN|PASSWORD|PASSPHRASE|DSN|DATABASE_URL)(?:_|$)`)
	publicName    = regexp.MustCompile(`(?:^|_)(?:VITE|PUBLIC|PUBLISHABLE|REACT_APP)(?:_|$)`)
)

func projectRoot(start, base string) (string, error) {
	dir, err := filepath.EvalSymlinks(start)
	if err != nil {
		return "", err
	}
	for ; filepath.Dir(dir) != dir; dir = filepath.Dir(dir) {
		// A folder profile may outlive its target. Keep unlink available.
		path, err := agent.ProjectProfilePath(catalog.Digest([2]string{base, dir}), false)
		if err == nil {
			_, err = os.Lstat(path)
		}
		if err == nil {
			return dir, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		for _, marker := range []string{".git", "composer.json", "package.json", "go.mod", ".env.example"} {
			info, err := os.Lstat(filepath.Join(dir, marker))
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return "", err
			}
			if info.Mode().IsRegular() || marker == ".git" && info.IsDir() {
				return dir, nil
			}
		}
	}
	return "", errors.New("no project found in this directory or its parents")
}

// Never evaluate project code, load a real .env or follow an example-file
// symlink. An untrusted checkout must not turn a scan into a file reader.
func projectSource(root *os.Root, name string) (string, error) {
	for path := name; path != "."; path = filepath.Dir(path) {
		info, err := root.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		if err != nil || info.Mode()&os.ModeSymlink != 0 || path == name && !info.Mode().IsRegular() {
			return "", fmt.Errorf("unsafe project source %s", name)
		}
	}
	f, err := root.OpenFile(name, os.O_RDONLY|unix.O_NONBLOCK|unix.O_NOFOLLOW, 0)
	if err != nil {
		return "", fmt.Errorf("cannot read project source %s", name)
	}
	defer f.Close()
	const limit = 1 << 20
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return "", fmt.Errorf("unsafe or oversized project source %s", name)
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(data) > limit {
		return "", fmt.Errorf("cannot read project source %s", name)
	}
	return string(data), nil
}

func scanProject(dir, base string) (projectScan, error) {
	root, err := projectRoot(dir, base)
	if err != nil {
		return projectScan{}, err
	}
	return scanFolder(root, base)
}

// init always targets the exact directory the owner chose. Only the web
// flow looks for a project root.
func scanFolder(dir, base string) (projectScan, error) {
	var p projectScan
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return p, err
	}
	p.root = root
	p.id = catalog.Digest([2]string{base, root})
	p.Name = filepath.Base(root)
	if !projectLabel.MatchString(p.Name) {
		p.Name = "local-project"
	}
	tree, err := os.OpenRoot(root)
	if err != nil {
		return p, err
	}
	defer tree.Close()
	plain := make(map[string]bool)
	mapped := make(map[string]projectVariable)
	for _, file := range []string{".env.example", "config/services.yaml", "compose.yaml", "compose.yml", "docker-compose.yml", "docker-compose.yaml", "@docker/local/compose.dev.yaml"} {
		text, err := projectSource(tree, file)
		if err != nil {
			return p, err
		}
		for line := range strings.SplitSeq(text, "\n") {
			line, _, _ = strings.Cut(line, "#")
			line = strings.TrimSpace(line)
			switch file {
			case ".env.example":
				if m := exampleKey.FindStringSubmatch(line); m != nil {
					plain[m[1]] = true
				}
			case "config/services.yaml":
				for _, m := range symfonyKey.FindAllStringSubmatch(line, -1) {
					plain[m[1]] = true
				}
			default:
				m := composeKey.FindStringSubmatch(line)
				if m == nil {
					continue
				}
				runtime, key := m[1], m[2]
				if !secretName.MatchString(runtime) || publicName.MatchString(runtime) || publicName.MatchString(key) {
					continue
				}
				v := projectVariable{Key: key, File: filepath.Join(filepath.Dir(file), ".env")}
				if old, ok := mapped[key]; ok {
					if old.File != v.File {
						return p, fmt.Errorf("ambiguous Compose mapping for %s", key)
					}
					v = old
				}
				if !slices.Contains(v.Runtime, runtime) {
					if len(v.Runtime) == 128 {
						return p, errors.New("too many Compose aliases for one variable")
					}
					v.Runtime = append(v.Runtime, runtime)
				}
				mapped[key] = v
			}
		}
	}
	for _, v := range mapped {
		for _, runtime := range v.Runtime {
			delete(plain, runtime)
		}
		delete(plain, v.Key)
		p.Variables = append(p.Variables, v)
	}
	for key := range plain {
		if secretName.MatchString(key) && !publicName.MatchString(key) {
			p.Variables = append(p.Variables, projectVariable{Key: key, File: ".env"})
		}
	}
	if err := p.findTargets(tree); err != nil {
		return p, err
	}
	if len(p.Variables) > 128 {
		return p, errors.New("more than 128 project variables, use a private agent profile")
	}
	slices.SortFunc(p.Variables, func(a, b projectVariable) int { return strings.Compare(a.Key, b.Key) })
	p.Revision = catalog.Digest([]any{p.id, p.Variables, p.targets})
	return p, nil
}

// Inspect names and metadata only. The Compose directory is eligible only
// for variables explicitly mapped by its local Compose declaration.
func (p *projectScan) findTargets(tree *os.Root) error {
	p.targets = map[string][]string{".": nil}
	for _, v := range p.Variables {
		p.targets[filepath.Dir(v.File)] = nil
	}
	for dir := range p.targets {
		entries, err := fs.ReadDir(tree.FS(), dir)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if !e.Type().IsRegular() || !mcp.LocalEnvName(e.Name()) {
				continue
			}
			file := filepath.Join(dir, e.Name())
			if mcp.CheckLocalTarget(filepath.Join(p.root, file)) == nil {
				p.targets[dir] = append(p.targets[dir], file)
			}
		}
		if len(p.targets[dir]) == 0 {
			delete(p.targets, dir)
		}
	}
	p.unavailable = make(map[string]bool)
	available := p.Variables[:0]
	for _, v := range p.Variables {
		files := p.targets[filepath.Dir(v.File)]
		if len(files) == 0 {
			p.unavailable[v.Key] = true
			for _, alias := range v.Runtime {
				p.unavailable[alias] = true
			}
			continue
		}
		v.File = files[0]
		available = append(available, v)
	}
	p.Variables = available
	return nil
}

func (p projectScan) link(base string) (string, error) {
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" ||
		u.Scheme != "https" && !(u.Scheme == "http" && hosts.Loopback(hosts.Name(u.Host))) {
		return "", errors.New("use a Keyfold HTTPS origin or a loopback server")
	}
	data, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	u.Path = "/personal/ai"
	if base64.RawURLEncoding.EncodedLen(len(data)) > 65536 {
		return "", errors.New("project link too large, use a private agent profile")
	}
	u.Fragment = "kf-project=" + base64.RawURLEncoding.EncodeToString(data)
	return u.String(), nil
}
