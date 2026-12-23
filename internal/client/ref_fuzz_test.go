package client

import "testing"

// A reference comes from a command line or a template file. The target proves
// one thing: ParseRef returns a name and a field or an error, and never
// panics. The seeds are the references the CLI tests use.
func FuzzParseRef(f *testing.F) {
	for _, ref := range []string{
		"kf://fake-db/host", "kf://fake-db/password", "kf://fake-db/username", "kf://fake-db/value",
		"kf://fake-db", "kf://fake site (2)/value", "kf://fake-missing",
		"kf://", "kf:///", "kf://fake-db/", "fake-db/value", "",
	} {
		f.Add(ref)
	}
	f.Fuzz(func(t *testing.T, ref string) {
		ParseRef(ref)
	})
}
