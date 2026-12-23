package main

import (
	"errors"
	"io"
	"os"

	"keyfold/internal/client"
)

// cmdSSHAgent serves the SSH keys allowed for the agent, or with -add,
// -remove or -list manages which ones are allowed.
func cmdSSHAgent(c *client.Client, args []string, stdout *os.File, stderr io.Writer) error {
	return errors.New("ssh-agent: not implemented")
}
