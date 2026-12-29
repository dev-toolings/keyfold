package gateway

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"keyfold/internal/access"
)

var commandEnv = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func ValidateCommand(r access.Rule) error {
	if r.Kind != "command" || !r.Approval || len(r.Command) == 0 || !filepath.IsAbs(r.Command[0]) ||
		r.Arguments != nil || r.Tool != "" || r.Method != "" || r.Path != "" || r.GitHub != nil {
		return errors.New("command needs approval and a fixed absolute executable")
	}
	for _, part := range r.Command {
		if strings.ContainsRune(part, 0) {
			return errors.New("invalid command argument")
		}
	}
	if r.Ref != "" || r.Env != "" {
		if strings.TrimSpace(r.Ref) == "" || !commandEnv.MatchString(r.Env) || strings.EqualFold(r.Env, "PATH") {
			return errors.New("command needs a reference and a valid credential variable")
		}
	}
	return nil
}

// Command runs the owner's trusted program. The caller enforces approval.
// Leave all standard streams nil so os/exec connects them to the null device.
func Command(ctx context.Context, r access.Rule, credential string) (any, error) {
	if err := ValidateCommand(r); err != nil {
		return nil, err
	}
	if (credential == "") != (r.Ref == "") {
		return nil, errors.New("invalid command credential")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, r.Command[0], r.Command[1:]...)
	cmd.Dir = "/"
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	if r.Env != "" {
		cmd.Env = append(cmd.Env, r.Env+"="+credential)
	}
	if cmd.Run() != nil || ctx.Err() != nil {
		return nil, errors.New("command failed")
	}
	return map[string]string{"status": "ok"}, nil
}
