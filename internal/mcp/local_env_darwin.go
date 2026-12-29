package mcp

import "golang.org/x/sys/unix"

func exchangeLocalEnv(dir int, tmp, name string) error {
	return unix.RenameatxNp(dir, tmp, dir, name, unix.RENAME_SWAP)
}
