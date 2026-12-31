// The trusted supervisor owns both the socket and the private configuration.
// It never mounts either in the workload. Only the owner-bound operation can
// consume the secret. No command, binding or field is provided by the caller.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"keyfold/internal/access"
	sdk "keyfold/packages/sdk/v1"
)

type mapping struct {
	Server      string `json:"server"`
	ID          string `json:"id"`
	Project     string `json:"project"`
	Environment string `json:"environment"`
	Operation   string `json:"operation"`
	Namespace   string `json:"namespace,omitempty"`
	Socket      string `json:"socket"`
	TokenFile   string `json:"tokenFile"`
}

var identifier = regexp.MustCompile("^[0-9a-f]{32}$")
var namespace = regexp.MustCompile("^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$")

func (m mapping) profile() string { return "machine." + m.ID + "." + m.Project }
func (m mapping) name() string {
	if m.Namespace != "" {
		return m.Operation + "." + m.Namespace
	}
	return m.Operation
}
func (m mapping) valid() bool {
	u, err := url.Parse(m.Server)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || m.Server != "https://"+u.Host || !identifier.MatchString(m.ID) || !identifier.MatchString(m.Project) {
		return false
	}
	switch m.Environment {
	case "prod", "preprod", "local":
	default:
		return false
	}
	switch m.Operation {
	case "terraform.plan", "ansible.lookup":
		return m.Namespace == ""
	case "kubernetes.sync":
		return namespace.MatchString(m.Namespace)
	}
	return false
}

type sessionClient interface {
	Session(context.Context) (sdk.Session, error)
	Invoke(context.Context, string) (json.RawMessage, error)
}

var errPending = errors.New("owner approval pending")

func guard(ctx context.Context, m mapping, token string, c sessionClient, transport http.RoundTripper) error {
	if !m.valid() || token == "" {
		return sdk.ErrInvalid
	}
	session, err := c.Session(ctx)
	if err != nil {
		return err
	}
	if session.Profile != m.profile() || len(session.Operations) != 1 {
		return sdk.ErrDenied
	}
	op := session.Operations[0]
	if op.Name != m.name() || op.Kind != "command" || op.Service != m.Environment || !op.Approval {
		return sdk.ErrDenied
	}
	body, _ := json.Marshal(map[string]string{"id": m.ID, "project": m.Project, "operation": m.Operation, "environment": m.Environment})
	req, err := http.NewRequestWithContext(ctx, "POST", m.Server+"/api/v1/machines/check", bytes.NewReader(body))
	if err != nil {
		return sdk.ErrInvalid
	}
	req.Header.Set("Authorization", "Machine "+token)
	req.Header.Set("Content-Type", "application/json")
	// One direct request. A redirect never receives the machine credential.
	response, err := transport.RoundTrip(req)
	if err != nil {
		return sdk.ErrUnavailable
	}
	response.Body.Close()
	if response.StatusCode >= 500 {
		return sdk.ErrUnavailable
	}
	if response.StatusCode != 204 {
		return sdk.ErrDenied
	}
	raw, err := c.Invoke(ctx, op.Name)
	if err != nil {
		return err
	}
	var reply struct{ Status string }
	if json.Unmarshal(raw, &reply) != nil {
		return sdk.ErrUnsupported
	}
	if reply.Status == "pending" {
		return errPending
	}
	if reply.Status != "ok" {
		return sdk.ErrDenied
	}
	return nil
}

func privateFile(path string) (*os.File, error) {
	if !filepath.IsAbs(path) {
		return nil, sdk.ErrInvalid
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, sdk.ErrInvalid
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || int(info.Sys().(*syscall.Stat_t).Uid) != os.Getuid() {
		f.Close()
		return nil, sdk.ErrInvalid
	}
	return f, nil
}

func run(args []string) error {
	if len(args) != 1 {
		return sdk.ErrInvalid
	}
	config, err := privateFile(args[0])
	if err != nil {
		return err
	}
	defer config.Close()
	var m mapping
	if access.Decode(config, &m, 8192) != nil || !m.valid() {
		return sdk.ErrInvalid
	}
	c, err := sdk.New(m.Socket)
	if err != nil {
		return err
	}
	f, err := privateFile(m.TokenFile)
	if err != nil {
		return err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 67))
	if err != nil || len(data) > 66 {
		return sdk.ErrInvalid
	}
	token := strings.TrimSuffix(strings.TrimSuffix(string(data), "\n"), "\r")
	if len(token) != 64 || !identifier.MatchString(token[:32]) || !identifier.MatchString(token[32:]) {
		return sdk.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	tr := &http.Transport{DisableKeepAlives: true, ResponseHeaderTimeout: 6 * time.Second, TLSHandshakeTimeout: 6 * time.Second}
	return guard(ctx, m, token, c, tr)
}
func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("ok")
}
