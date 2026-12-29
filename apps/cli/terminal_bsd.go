//go:build darwin || dragonfly || freebsd || netbsd || openbsd

package main

import "golang.org/x/sys/unix"

const (
	ttyGet   = unix.TIOCGETA
	ttySet   = unix.TIOCSETA
	ttyFlush = unix.TIOCSETAF
)
