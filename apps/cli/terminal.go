package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"golang.org/x/sys/unix"
	"golang.org/x/term"
)

// Silence echo before announcing that the terminal is ready for input.
// ReadPassword changes the terminal only once it starts reading, which is
// too late for a client that responds immediately to the prompt.
func readPassword(stdin *os.File, stderr io.Writer, prompt string) (value string, err error) {
	fd := int(stdin.Fd())
	saved, err := unix.IoctlGetTermios(fd, ttyGet)
	if err != nil {
		return "", errors.New("the master password must be typed on a terminal")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGHUP, syscall.SIGTERM)
	defer stop()
	hidden := *saved
	hidden.Lflag &^= unix.ECHO | unix.ECHONL
	hidden.Lflag |= unix.ICANON | unix.ISIG
	hidden.Iflag |= unix.ICRNL
	if err := unix.IoctlSetTermios(fd, ttySet, &hidden); err != nil {
		return "", err
	}
	defer func() {
		// Discard any partial input on cancellation before returning to the shell.
		var restore error
		if err != nil {
			restore = unix.IoctlSetTermios(fd, ttyFlush, saved)
		} else {
			restore = unix.IoctlSetTermios(fd, ttySet, saved)
		}
		if restore != nil {
			value, err = "", errors.Join(err, restore)
		}
		fmt.Fprintln(stderr)
	}()
	if _, err := fmt.Fprint(stderr, prompt); err != nil {
		return "", err
	}
	if err := waitForPassword(ctx, fd); err != nil {
		return "", err
	}
	b, err := term.ReadPassword(fd)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// In canonical mode the terminal becomes readable when the line is ready.
// Wake on interruption without leaving a reader consuming the shell's input.
func waitForPassword(ctx context.Context, fd int) error {
	r, w, err := os.Pipe()
	if err != nil {
		return err
	}
	defer r.Close()
	defer w.Close()
	stop := context.AfterFunc(ctx, func() { w.Close() })
	defer stop()
	fds := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}, {Fd: int32(r.Fd()), Events: unix.POLLIN}}
	for {
		_, err := unix.Poll(fds, -1)
		if ctx.Err() != nil {
			return errors.New("input cancelled")
		}
		if err == unix.EINTR {
			continue
		}
		if err != nil {
			return err
		}
		if fds[0].Revents&unix.POLLIN == 0 {
			return io.EOF
		}
		return nil
	}
}
