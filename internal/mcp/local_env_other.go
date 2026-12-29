//go:build !linux && !darwin

package mcp

import "errors"

func exchangeLocalEnv(dir int, tmp, name string) error {
	return errors.New("atomic exchange of existing dotenv files is unavailable on this platform")
}
