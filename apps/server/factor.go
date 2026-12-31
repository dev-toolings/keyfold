package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func readFactorKey(path string, roots []string) ([]byte, error) {
	if path == "" {
		return nil, nil
	}
	invalid := errors.New("factor key must be a private regular file of 32 bytes outside served and vault directories")
	if !filepath.IsAbs(path) {
		return nil, invalid
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, invalid
	}
	for _, root := range roots {
		if root == "" {
			continue
		}
		abs, err := filepath.Abs(root)
		if err != nil {
			return nil, invalid
		}
		real, err := filepath.EvalSymlinks(abs)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil || real == "/" || strings.HasPrefix(resolved, real+"/") {
			return nil, invalid
		}
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() != 32 {
		return nil, invalid
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, invalid
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return nil, invalid
	}
	data, err := io.ReadAll(io.LimitReader(f, 33))
	if err != nil || len(data) != 32 {
		return nil, invalid
	}
	return data, nil
}
