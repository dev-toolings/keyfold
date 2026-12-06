package main

import (
	"errors"
	"fmt"
	"io"
	"keyfold/internal/client"
	"time"
)

// cmdRead prints the field a reference points to. run refuses a terminal
// stdout before calling it, as for get.
func cmdRead(c *client.Client, args []string, stdout io.Writer) error {
	if len(args) != 1 {
		return errors.New("usage: kf read kf://<name>/<field>")
	}
	if _, _, err := client.ParseRef(args[0]); err != nil {
		return err
	}
	_, entries, err := c.Open()
	if err != nil {
		return err
	}
	defer c.Logout()
	v, err := client.Resolve(entries, args[0], time.Now())
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(stdout, v)
	return err
}
