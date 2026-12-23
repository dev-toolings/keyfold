package main

import (
	"errors"
	"io"
	"os"

	"keyfold/internal/client"
)

// cmdGitCredential is the git credential helper. It returns the exit code.
func cmdGitCredential(c *client.Client, args []string, stdin io.Reader, stdout *os.File, stderr io.Writer) (int, error) {
	return 0, errors.New("git-credential: not implemented")
}
