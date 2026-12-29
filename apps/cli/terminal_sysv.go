//go:build aix || linux || solaris

package main

import "golang.org/x/sys/unix"

const (
	ttyGet   = unix.TCGETS
	ttySet   = unix.TCSETS
	ttyFlush = unix.TCSETSF
)
