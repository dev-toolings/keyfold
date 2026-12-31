package transfer

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"keyfold/internal/vault"
	"strconv"
	"strings"
)

type bwCredential struct {
	ID           string          `json:"credentialId"`
	Type         string          `json:"keyType"`
	Algorithm    string          `json:"keyAlgorithm"`
	Curve        string          `json:"keyCurve"`
	Value        string          `json:"keyValue"`
	RP           string          `json:"rpId"`
	Handle       string          `json:"userHandle"`
	User         string          `json:"userName"`
	Counter      json.RawMessage `json:"counter"`
	Created      string          `json:"creationDate"`
	Discoverable string          `json:"discoverable"`
	RPName       string          `json:"rpName,omitempty"`
	Display      string          `json:"userDisplayName,omitempty"`
}

func importCredentials(item *vault.Item, row *Row, credentials []json.RawMessage) {
	seen := map[string]bool{}
	for _, raw := range credentials {
		var k bwCredential
		if json.Unmarshal(raw, &k) != nil || k.Type != "public-key" || k.Algorithm != "ECDSA" || k.Curve != "P-256" || k.ID == "" || k.RP == "" || k.Handle == "" || k.Discoverable == "false" {
			row.loss("unsupported-passkey")
			continue
		}
		n, err := strconv.ParseUint(strings.Trim(string(k.Counter), `"`), 10, 32)
		der, decodeErr := base64.RawURLEncoding.DecodeString(strings.TrimRight(k.Value, "="))
		parsed, parseErr := x509.ParsePKCS8PrivateKey(der)
		key, ok := parsed.(*ecdsa.PrivateKey)
		if err != nil || decodeErr != nil || parseErr != nil || !ok || key.Curve != elliptic.P256() {
			row.loss("invalid-passkey")
			continue
		}
		if seen[k.ID] {
			row.loss("duplicate-passkey")
			continue
		}
		seen[k.ID] = true
		if k.RPName != "" || k.Display != "" {
			row.loss("passkey-display-names")
		}
		item.Passkeys = append(item.Passkeys, vault.Passkey{CredentialID: k.ID, RPID: k.RP, UserHandle: k.Handle, UserName: k.User, PrivateKey: base64.StdEncoding.EncodeToString(der), Counter: uint32(n), CreatedAt: k.Created})
	}
}
func exportCredentials(keys []vault.Passkey) ([]json.RawMessage, error) {
	var result []json.RawMessage
	for _, k := range keys {
		der, err := base64.StdEncoding.DecodeString(k.PrivateKey)
		if err != nil {
			return nil, err
		}
		data, err := json.Marshal(bwCredential{ID: k.CredentialID, Type: "public-key", Algorithm: "ECDSA", Curve: "P-256", Value: base64.RawURLEncoding.EncodeToString(der), RP: k.RPID, Handle: k.UserHandle, User: k.UserName, Counter: json.RawMessage(strconv.Quote(strconv.FormatUint(uint64(k.Counter), 10))), Created: k.CreatedAt, Discoverable: "true"})
		if err != nil {
			return nil, err
		}
		result = append(result, data)
	}
	return result, nil
}
