package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"keyfold/internal/api"
	"keyfold/internal/store"
)

func TestProbeReportsWhetherTheServerIsAlive(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	vault := httptest.NewServer(api.New(st, api.Options{}))
	defer vault.Close()
	_, port, err := net.SplitHostPort(vault.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}

	for _, listen := range []string{"127.0.0.1:" + port, "0.0.0.0:" + port, ":" + port} {
		if err := probeAlive(listen); err != nil {
			t.Errorf("probeAlive(%q) = %v, want nil: the server is up", listen, err)
		}
	}

	other := httptest.NewServer(http.NotFoundHandler())
	defer other.Close()
	if err := probeAlive(other.Listener.Addr().String()); err == nil {
		t.Error("probeAlive is nil for a server that answers 404")
	}
	gone := other.Listener.Addr().String()
	other.Close()
	if err := probeAlive(gone); err == nil {
		t.Error("probeAlive is nil when nothing listens")
	}
	if err := probeAlive("no-port"); err == nil {
		t.Error("probeAlive is nil for an address without a port")
	}
}
