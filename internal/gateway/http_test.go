package gateway

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"keyfold/internal/access"
)

func apiFixture(origin string) access.Rule {
	return access.Rule{Operation: access.Operation{Kind: "api", Method: "GET", Path: "/repos/example/project/pulls/42"}, Origin: origin, Ref: "kf://fixture/value", Fields: []string{"state"}}
}

func TestRemoteRequest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.ContentLength != 0 {
			t.Error("unexpected request")
		}
		switch r.RequestURI {
		case "/repos/example/project/pulls/42":
			if r.Header.Get("Authorization") != "Bearer fixture-token" {
				t.Error("wrong authorization")
			}
		case "/issues/DEV-42":
			if r.Header.Get("X-Api-Key") != "fixture-token" || r.Header.Get("Authorization") != "" {
				t.Error("wrong api key")
			}
		default:
			t.Error("wrong target")
		}
		w.Header().Set("X-Private", "fixture-token")
		fmt.Fprint(w, `{"state":"open","extra":"fixture-token"}`)
	}))
	defer srv.Close()
	rule := apiFixture(srv.URL)
	for _, path := range []string{rule.Path, "/issues/DEV-42"} {
		if path != rule.Path {
			rule.Header = "X-Api-Key"
			rule.Path = path
		}
		got, err := Remote(t.Context(), rule, "fixture-token")
		if err != nil || !reflect.DeepEqual(got, map[string]any{"state": "open"}) {
			t.Fatal("expected only state", err)
		}
	}
}

func TestRemoteValidation(t *testing.T) {
	for _, edit := range []func(*access.Rule){
		func(r *access.Rule) { r.Path = "/issues?x=1" },
		func(r *access.Rule) { r.Path = "/other/../issues" },
		func(r *access.Rule) { r.Path = "//example.org" },
		func(r *access.Rule) { r.Path = "/%2e/issues" },
		func(r *access.Rule) { r.Origin = "http://example.org" },
		func(r *access.Rule) { r.Origin = "https://example.org/api" },
		func(r *access.Rule) { r.Origin = "https://user@example.org" },
		func(r *access.Rule) { r.Method = "CONNECT" },
		func(r *access.Rule) { r.Arguments = map[string]any{"extra": true} },
		func(r *access.Rule) { r.Ref = "" },
		func(r *access.Rule) { r.Fields = nil },
		func(r *access.Rule) { r.Header = "Host" },
		func(r *access.Rule) { r.Prefix = "x\r\n" },
	} {
		rule := apiFixture("https://example.org")
		edit(&rule)
		if ValidateRemote(rule) == nil {
			t.Errorf("accepted invalid rule %+v", rule)
		}
	}
}

func TestRemoteUnsafeResponse(t *testing.T) {
	for _, body := range []string{`{"state":"fixture\u002dtoken"}`, `{"state":null}`, `{"state":{"other":true}}`, `{}`, `{"state":true}{}`, `{"state":true}` + strings.Repeat(" ", 1<<20), "redirect", "failure"} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/other" {
				t.Error("redirect followed")
				return
			}
			switch body {
			case "redirect":
				http.Redirect(w, r, "/other", 302)
			case "failure":
				http.Error(w, "fixture-token", 500)
			default:
				fmt.Fprint(w, body)
			}
		}))
		got, err := Remote(t.Context(), apiFixture(srv.URL), "fixture-token")
		srv.Close()
		if err == nil || got != nil || strings.Contains(err.Error(), "fixture-token") {
			t.Fatal("unsafe response")
		}
	}
}

func TestPublicRemote(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("unexpected authorization")
		}
		fmt.Fprint(w, `{"state":"open"}`)
	}))
	defer srv.Close()
	rule := apiFixture(srv.URL)
	rule.Public = true
	rule.Ref = ""
	if got, err := Remote(t.Context(), rule, ""); err != nil || !reflect.DeepEqual(got, map[string]any{"state": "open"}) {
		t.Fatal(got, err)
	}
	if _, err := Remote(t.Context(), rule, "fixture"); err == nil {
		t.Fatal("public request accepted credential")
	}
	for _, edit := range []func(*access.Rule){
		func(r *access.Rule) { r.Ref = "kf://fixture/value" },
		func(r *access.Rule) { r.Header = "X-Api-Key" },
		func(r *access.Rule) { r.Prefix = "Bearer " },
		func(r *access.Rule) { r.GitHub = &access.GitHubApp{} },
	} {
		bad := rule
		edit(&bad)
		if ValidateRemote(bad) == nil {
			t.Error("accepted public credential binding")
		}
	}
}
