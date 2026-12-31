package main

import (
	"errors"
	"fmt"
	"io"
	"time"

	"keyfold/internal/client"
)

func cmdTrash(c *client.Client, args []string, stdout io.Writer) error {
	list := len(args) == 0 || len(args) == 1 && args[0] == "list"
	restore := len(args) == 2 && args[0] == "restore"
	purge := len(args) == 3 && args[0] == "purge" && args[2] == "--confirm"
	if !list && !restore && !purge {
		return errors.New("usage: kf trash [list|restore ID|purge ID --confirm]")
	}
	id, _, err := c.Open()
	if err != nil {
		return err
	}
	defer c.Logout()
	rows, err := c.Trash(id)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if list {
			name := row.Name
			if row.Unreadable {
				name = "[unreadable]"
			}
			if _, err := fmt.Fprintf(stdout, "%s\t%s\t%q\n", row.ID, row.Expires.Format(time.RFC3339), name); err != nil {
				return err
			}
		} else if row.ID == args[1] {
			if restore {
				return c.RestoreTrash(id, row)
			}
			return c.PurgeTrash(row)
		}
	}
	if !list {
		return errors.New("no such item in trash")
	}
	return nil
}
