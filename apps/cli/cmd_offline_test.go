package main

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"keyfold/internal/api"
	"keyfold/internal/client"
	"keyfold/internal/kftest"
)

func TestOfflineCommands(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	server, st, _ := kftest.SetupVault(t)
	kftest.Set(t, server, "demo", "synthetic-value", "login")
	var refuse atomic.Bool
	handler := api.New(st, api.Options{})
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if refuse.Load() && r.URL.Path == "/api/v1/items" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	defer proxy.Close()
	c := &client.Client{Base: proxy.URL}
	password := "fake-master-123"
	invoke := func(success bool, args ...string) string {
		t.Helper()
		var status bytes.Buffer
		out := kftest.FileWith(t, "")
		err := cmdOffline(c, args, func(string) (string, error) { return password, nil }, out, &status)
		if (err == nil) != success {
			t.Fatalf("%v: %v", args, err)
		}
		data, err := os.ReadFile(out.Name())
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(status.String(), "synthetic-value") || (!success && len(data) > 0) {
			t.Fatal("unexpected output")
		}
		return string(data)
	}
	invoke(false, "list")
	invoke(true, "sync")
	files, _ := filepath.Glob(filepath.Join(dir, "keyfold", "offline", "*.age"))
	if len(files) != 1 {
		t.Fatal("expected one encrypted snapshot")
	}
	b, err := os.ReadFile(files[0])
	if err != nil || bytes.Contains(b, []byte("synthetic-value")) {
		t.Fatal("unsafe storage")
	}
	if err := os.Chmod(files[0], 0644); err != nil {
		t.Fatal(err)
	}
	invoke(false, "list")
	if err := os.Chmod(files[0], 0600); err != nil {
		t.Fatal(err)
	}
	password = "wrong"
	invoke(false, "read", "kf://demo")
	password = "fake-master-123"
	invoke(false, "set", "demo")
	if invoke(true, "read", "kf://demo") != "synthetic-value\n" {
		t.Fatal("wrong field")
	}
	if !strings.Contains(invoke(true, "search", "DEM"), "demo") {
		t.Fatal("missing name")
	}
	kftest.Set(t, server, "demo", "changed", "login")
	invoke(true, "sync")
	if invoke(true, "read", "kf://demo") != "changed\n" {
		t.Fatal("stale snapshot")
	}
	if _, err := loadOffline(files[0], proxy.URL, password, time.Now().Add(offlineLifetime)); err == nil {
		t.Fatal("expired snapshot unlocked")
	}
	refuse.Store(true)
	invoke(false, "sync")
	proxy.Close()
	invoke(false, "sync")
	if invoke(true, "read", "kf://demo") != "changed\n" {
		t.Fatal("failed sync replaced local copy")
	}
	c.Base = "http://127.0.0.1:1"
	invoke(false, "sync")
	invoke(false, "list")
	c.Base = proxy.URL
	invoke(true, "remove")
	invoke(false, "list")
	if _, err := os.Stat(files[0]); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("file still present")
	}
}

func TestOfflineReadRefusesTerminalBeforeUnlock(t *testing.T) {
	tty := openPTY(t)
	err := cmdOffline(&client.Client{}, []string{"read", "kf://example"}, func(string) (string, error) {
		t.Fatal("prompted for a password before checking the destination")
		return "", nil
	}, tty, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "terminal") {
		t.Fatal("terminal destination accepted")
	}
}
