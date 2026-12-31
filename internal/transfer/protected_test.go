package transfer

import (
	"strings"
	"testing"
)

// Synthetic fixture generated independently with Python cryptography.
func TestProtected(t *testing.T) {
	const fixture = `{"encrypted": true, "passwordProtected": true, "kdfType": 0, "kdfIterations": 5000, "salt": "AAECAwQFBgcICQoLDA0ODw==", "encKeyValidation_DO_NOT_EDIT": "2.AQEBAQEBAQEBAQEBAQEBAQ==|yWoV2QD8DNx4UIkFJJmBDnlgtI6zPK9E0jT0pG9Cff1lavJXdpthM1tIVfx+caJ3|KAJnQ3Cm+fq8tTK1HSpbB/WZ6ohHFTkye1xhqpXDKNw=", "data": "2.AgICAgICAgICAgICAgICAg==|wC0M6c4MJRn2gHTC4IMJEMJRIkNzIhSJWe3yQ1Gg9b5hNmhdF2rs6S2G7AIqqne4|5vy2RbCj53FhKInVtcZ3MJhSNWeZC2DYCiwTK/0+7jU="}`
	prompt := func() (string, error) { return "test-only", nil }
	got, err := OpenBitwarden([]byte(fixture), prompt)
	if err != nil || !strings.Contains(string(got), "example") {
		t.Fatal("valid export rejected")
	}
	if _, err := OpenBitwarden([]byte(fixture), func() (string, error) { return "wrong", nil }); err == nil {
		t.Fatal("accepted wrong password")
	}
	for _, bad := range []string{strings.Replace(fixture, `"data": "2.`, `"data": "2.!`, 1), strings.Replace(fixture, "5000", "999999999", 1), `{"encrypted":true}`} {
		if _, err := OpenBitwarden([]byte(bad), prompt); err == nil {
			t.Fatal("accepted invalid export")
		}
	}
}
