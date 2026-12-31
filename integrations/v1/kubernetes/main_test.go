package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

type fake func(*http.Request) (*http.Response, error)

func (f fake) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestOwnedMapping(t *testing.T) {
	for _, test := range []struct {
		owner, existing string
		status          int
		wantErr         bool
		writes          int
	}{
		{"a", "b2xk", 200, false, 1}, {"a", "bmV3", 200, false, 0}, {"b", "", 200, true, 0}, {"a", "", 503, true, 0}, {"a", "", 403, true, 0},
	} {
		writes := 0
		transport := fake(func(r *http.Request) (*http.Response, error) {
			if r.URL.Path != "/api/v1/namespaces/demo/secrets/keyfold" {
				t.Fatal("unrelated resource")
			}
			if r.Method == "PATCH" {
				writes++
				var patch []map[string]string
				if json.NewDecoder(r.Body).Decode(&patch) != nil || len(patch) != 3 || patch[0]["value"] != "uid" || patch[1]["value"] != "rv" || patch[2]["path"] != "/data/token" || patch[2]["value"] != "bmV3" {
					t.Fatal("unsafe patch")
				}
			}
			return &http.Response{StatusCode: test.status, Body: io.NopCloser(strings.NewReader(`{"metadata":{"uid":"uid","resourceVersion":"rv","annotations":{"keyfold.io/machine":"` + strings.Repeat(test.owner, 32) + `"}},"data":{"token":"` + test.existing + `"}}`))}, nil
		})
		err := syncSecret(context.Background(), transport, "demo", "keyfold", "token", strings.Repeat("a", 32), "fixture", "new")
		if (err != nil) != test.wantErr || writes != test.writes {
			t.Fatal("incorrect reconciliation")
		}
	}
}
