package api

import (
	"crypto/rand"
	"crypto/rsa"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestOrganizationToken(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	claims := jwt.RegisteredClaims{Issuer: "https://identity.test", Audience: jwt.ClaimStrings{"family"}, Subject: "subject-1", ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Minute))}
	tok, err := jwt.NewWithClaims(jwt.SigningMethodRS256, claims).SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	cfg := federation{claims.Issuer, "family", &key.PublicKey}
	if !cfg.verify(tok, "subject-1") || cfg.verify(tok, "subject-2") || cfg.verify("", "subject-1") {
		t.Fatal("identity binding failed")
	}
	cfg.audience = "other"
	if cfg.verify(tok, "subject-1") {
		t.Fatal("wrong organization")
	}
}

func TestDirectoryReconciliation(t *testing.T) {
	f := newHousehold("owner")
	f.Members["second"] = "member"
	f.Directory = newDirectory()
	user := directoryUser{ID: "second", ExternalID: "stable", UserName: "display", Active: true}
	if !f.provision(user, time.Now()) {
		t.Fatal("provision")
	}
	other := user
	other.ID = "other"
	if f.provision(other, time.Now()) {
		t.Fatal("duplicate external ID accepted")
	}
	user.Active = false
	if !f.provision(user, time.Now()) || f.Members["second"] != "" || f.Directory.permit("second") {
		t.Fatal("deactivation failed")
	}
	user.ID = "owner"
	user.ExternalID = "principal"
	if f.provision(user, time.Now()) {
		t.Fatal("owner disabled")
	}
}
