package mcp

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"unicode"

	"golang.org/x/sys/unix"
	"keyfold/internal/vault"
)

var (
	errLocalEnv  = errors.New("unsafe local env delivery")
	bareEnvValue = regexp.MustCompile(`^[a-zA-Z0-9_./+~=:@%-]+$`)
	envFilename  = regexp.MustCompile(`^\.env(?:\.[a-zA-Z0-9_-]+)*$`)
)

// LocalEnvName accepts dotenv files, including compound suffixes, but
// excludes shared templates and backup files from secret delivery.
func LocalEnvName(name string) bool {
	if !envFilename.MatchString(name) {
		return false
	}
	for _, part := range strings.Split(strings.ToLower(name), ".") {
		switch part {
		case "example", "sample", "template", "dist", "bak":
			return false
		}
	}
	return true
}

func validLocalEnv(path string) bool {
	return filepath.IsAbs(path) && filepath.Clean(path) == path && LocalEnvName(filepath.Base(path)) &&
		strings.IndexFunc(path, unicode.IsControl) < 0
}

// Keep the directory open across the read and replacement. No part of the
// owner-approved path may be redirected through a symbolic link.
func localEnvDir(path string) (int, error) {
	if !validLocalEnv(path) {
		return -1, errLocalEnv
	}
	const flags = unix.O_RDONLY | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC
	fd, err := unix.Open("/", flags, 0)
	if err != nil {
		return -1, err
	}
	for _, part := range strings.Split(strings.TrimPrefix(filepath.Dir(path), "/"), "/") {
		next, err := unix.Openat(fd, part, flags, 0)
		unix.Close(fd)
		if err != nil {
			return -1, err
		}
		fd = next
	}
	var st unix.Stat_t
	if unix.Fstat(fd, &st) != nil || int(st.Uid) != os.Getuid() || st.Mode&0022 != 0 {
		unix.Close(fd)
		return -1, errLocalEnv
	}
	return fd, nil
}

// CheckLocalTarget only inspects metadata. The write repeats every check
// on the opened file and requires an existing destination at publication.
func CheckLocalTarget(path string) error {
	fd, err := localEnvDir(path)
	if err != nil {
		return errors.New("use a directory you own without group or other write access or symbolic links")
	}
	defer unix.Close(fd)
	info, err := os.Lstat(path)
	if err != nil || !safeLocalFile(info) {
		return errors.New("use an existing regular .env or .env.* you own, mode 0600, with one link and at most 1 MiB")
	}
	return nil
}

func safeLocalFile(info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && info.Mode() == 0600 && info.Size() <= maxPushFile && int(st.Uid) == os.Getuid() && st.Nlink == 1
}

func readLocalEnv(dir int, name string) ([]byte, os.FileInfo, error) {
	fd, err := unix.Openat(dir, name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, nil, err
	}
	f := os.NewFile(uintptr(fd), name)
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !safeLocalFile(info) {
		return nil, nil, errLocalEnv
	}
	data, err := io.ReadAll(io.LimitReader(f, maxPushFile+1))
	if err != nil || len(data) > maxPushFile {
		return nil, nil, errLocalEnv
	}
	return data, info, nil
}

// Replace only the selected value. A line inside another variable's quoted
// text is never an assignment. A duplicate target is ambiguous across loaders.
func editLocalEnv(data []byte, key string, item vault.Item) ([]byte, string, error) {
	text := string(data)
	start, end, matches := -1, -1, 0
	var current string
	valid := scanEnv(text, func(name, value string, from, to int) {
		if name == key {
			start, end, current = from, to, value
			matches++
		}
	})
	if !valid || matches > 1 || strings.ContainsRune(text, 0) || strings.ContainsAny(item.Value, "\x00\r\n") {
		return nil, "", errLocalEnv
	}
	status := pushStatus(item, current)
	if status == "unchanged" || status == "conflict" {
		return nil, status, nil
	}
	encoded := item.Value
	if !bareEnvValue.MatchString(encoded) {
		encoded = "'" + item.Value + "'"
		if !readsBack(encoded, item.Value) {
			return nil, "", errLocalEnv
		}
	} else if start >= 0 && end > start && (text[start] == '"' || text[start] == '\'') {
		quote := text[start : start+1]
		encoded = quote + encoded + quote
	}
	if start >= 0 {
		text = text[:start] + encoded + text[end:]
	} else {
		eol := "\n"
		if strings.Contains(text, "\r\n") {
			eol = "\r\n"
		}
		if text != "" && !strings.HasSuffix(text, "\n") {
			text += eol
		}
		text += key + "=" + encoded + eol
	}
	if len(text) > maxPushFile {
		return nil, "", errLocalEnv
	}
	return []byte(text), status, nil
}

func writeLocalEnv(ctx context.Context, path, key string, item vault.Item) (string, error) {
	dir, err := localEnvDir(path)
	if err != nil {
		return "", err
	}
	defer unix.Close(dir)
	// Serialize Keyfold writers even when replacing the file changes its inode.
	if err := unix.Flock(dir, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return "", err
	}
	name := filepath.Base(path)
	before, original, err := readLocalEnv(dir, name)
	if err != nil {
		return "", err
	}
	data, status, err := editLocalEnv(before, key, item)
	if err != nil || data == nil {
		return status, err
	}
	tmp := ".kf-env-" + rand.Text()
	fd, err := unix.Openat(dir, tmp, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC, 0600)
	if err != nil {
		return "", err
	}
	defer unix.Unlinkat(dir, tmp, 0)
	f := os.NewFile(uintptr(fd), tmp)
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	current, now, err := readLocalEnv(dir, name)
	if err != nil || !os.SameFile(original, now) || !bytes.Equal(before, current) {
		return "", errLocalEnv
	}
	// A normal rename would recreate a file removed after the last read.
	// Exchange requires both names to exist at the instant of the swap.
	if err := exchangeLocalEnv(dir, tmp, name); err != nil {
		return "", err
	}
	return status, nil
}
