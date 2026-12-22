package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"keyfold/internal/client"
	"keyfold/internal/kftest"
)

// An invisible character in the TOTP code used to be reported as "server
// unreachable" by unlock and rekey.
func TestTOTPInput(t *testing.T) {
	commands := map[string]func(*client.Client, func(string) (string, error)) error{
		"unlock": func(c *client.Client, password func(string) (string, error)) error {
			return cmdUnlock(c, nil, password, io.Discard)
		},
		"rekey": func(c *client.Client, password func(string) (string, error)) error {
			return cmdRekey(c, password, io.Discard)
		},
	}
	for name, command := range commands {
		for _, tc := range []struct{ typed, sent string }{
			{"123456", "123456"},
			{" 123 456\r", "123456"},
			{"\x1b[D123456", ""},
			{"123456\x7f", ""},
			{"12345", ""},
			{"", ""},
		} {
			t.Run(fmt.Sprintf("%s/%q", name, tc.typed), func(t *testing.T) {
				kftest.RuntimeDir(t)
				sent := ""
				mux := http.NewServeMux()
				mux.HandleFunc("GET /api/v1/status", func(w http.ResponseWriter, r *http.Request) {
					io.WriteString(w, `{"initialized":true,"totp":true}`)
				})
				mux.HandleFunc("GET /api/v1/identity", func(w http.ResponseWriter, r *http.Request) {
					sent = r.Header.Get("X-TOTP-Code")
					w.WriteHeader(http.StatusForbidden)
					io.WriteString(w, `{"error":"fake refusal"}`)
				})
				ts := httptest.NewServer(mux)
				t.Cleanup(ts.Close)

				err := command(&client.Client{Base: ts.URL}, func(prompt string) (string, error) {
					if prompt == "TOTP code: " {
						return tc.typed, nil
					}
					return "fake-master-password", nil
				})
				want := "invalid TOTP code"
				if tc.sent != "" {
					want = "fake refusal"
				}
				if err == nil || !strings.Contains(err.Error(), want) {
					t.Errorf("typed %q: error = %v, want %q", tc.typed, err, want)
				}
				if sent != tc.sent {
					t.Errorf("typed %q: sent %q, want %q", tc.typed, sent, tc.sent)
				}
			})
		}
	}
}
