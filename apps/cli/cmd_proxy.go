package main

import (
	"errors"
	"io"
	"os"

	"keyfold/internal/client"
)

// cmdProxy forwards requests to the upstreams of proxy.json with the vault
// credential added. With a command, it returns that command's exit code.
func cmdProxy(c *client.Client, args []string, stdin *os.File, stdout, stderr io.Writer) (int, error) {
	return 0, errors.New("proxy: not implemented")
}
