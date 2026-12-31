// One reconciliation for an already provisioned, owner-labelled Secret.
// Invoke through a fixed, approved command with a namespace-local account.
package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
)

const mounted = "/var/run/secrets/kubernetes.io/serviceaccount/"

var denied = errors.New("mapping unavailable")
var name = regexp.MustCompile("^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$")
var id = regexp.MustCompile("^[a-f0-9]{32}$")
var field = regexp.MustCompile("^[a-zA-Z0-9_-]{1,128}$")

func syncSecret(ctx context.Context, tr http.RoundTripper, namespace, secret, key, machine, token, value string) error {
	if !name.MatchString(namespace) || !name.MatchString(secret) || !field.MatchString(key) || !id.MatchString(machine) || token == "" || value == "" {
		return denied
	}
	endpoint := "https://kubernetes.default.svc/api/v1/namespaces/" + namespace + "/secrets/" + secret
	send := func(method string, body []byte) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(body))
		if err != nil {
			return nil, denied
		}
		req.Header.Set("Authorization", "Bearer "+token)
		if method == "PATCH" {
			req.Header.Set("Content-Type", "application/json-patch+json")
		}
		r, err := tr.RoundTrip(req)
		if err != nil {
			return nil, denied
		}
		if r.StatusCode != 200 {
			r.Body.Close()
			return nil, denied
		}
		return r, nil
	}
	r, err := send("GET", nil)
	if err != nil {
		return err
	}
	defer r.Body.Close()
	var current struct {
		Metadata struct {
			UID, ResourceVersion string
			Annotations          map[string]string
		}
		Data map[string]string
	}
	if json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&current) != nil {
		return denied
	}
	meta := current.Metadata
	if meta.UID == "" || meta.ResourceVersion == "" || meta.Annotations["keyfold.io/machine"] != machine {
		return denied
	}
	before, ok := current.Data[key]
	if !ok {
		return denied
	}
	after := base64.StdEncoding.EncodeToString([]byte(value))
	if before == after {
		return nil
	}
	payload, _ := json.Marshal([]map[string]string{
		{"op": "test", "path": "/metadata/uid", "value": meta.UID},
		{"op": "test", "path": "/metadata/resourceVersion", "value": meta.ResourceVersion},
		{"op": "replace", "path": "/data/" + key, "value": after},
	})
	updated, err := send("PATCH", payload)
	if err != nil {
		return err
	}
	return updated.Body.Close()
}

func run(args []string) error {
	if len(args) != 4 {
		return denied
	}
	ns, err := os.ReadFile(mounted + "namespace")
	if err != nil || strings.TrimSpace(string(ns)) != args[0] {
		return denied
	}
	token, err := os.ReadFile(mounted + "token")
	if err != nil {
		return denied
	}
	ca, err := os.ReadFile(mounted + "ca.crt")
	if err != nil {
		return denied
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(ca) {
		return denied
	}
	tr := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return syncSecret(ctx, tr, args[0], args[1], args[2], args[3], strings.TrimSpace(string(token)), os.Getenv("KEYFOLD_APPROVED_VALUE"))
}
func main() {
	if run(os.Args[1:]) != nil {
		fmt.Fprintln(os.Stderr, "not ready")
		os.Exit(1)
	}
	fmt.Println("ready")
}
