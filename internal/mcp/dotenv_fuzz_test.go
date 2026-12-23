package mcp

import "testing"

// kf.importEnv parses an env file read from another host. The target proves
// one thing: parseEnv returns, and never panics. The seeds are the env files
// the tests of this package use.
func FuzzParseEnv(f *testing.F) {
	for _, env := range []string{
		"# comment\nexport API_KEY=\"fake-api-value-1\"\nDB_PASSWORD=fake-db-value-2 # inline\nEMPTY=\nOTHER='fake-other-3'\n",
		"API_KEY=fake-api-rotated\nDB_PASSWORD=fake-db-value-2\nEMPTY=\nOTHER='fake-other-3'\n" +
			"QUOTED=\"fake-quoted-4\" # note\nPEM=\"-----BEGIN-----\nMIIBfakepem5AAJB=\n-----END-----\"\nESC=\"fake-a\\\"b\\nc\"\n" +
			"SQ='it\\'s\nFRAGMENT=fake-frag-7'\n" +
			"BROKEN=\"fake-unterminated\nLOOKS_LIKE_KEY=fake-tail-6\n",
		"# fake comment\nexport APP_SECRET=fake-old-app-1\n  OPENAI_API_KEY=\"fake-hand-changed\"\r\nEMPTY_ONE=\nUNCHANGED=fake-same-4\nKEEP=fake-untouched # stays",
		"K='fake-a\\",
		"K=\"fake-a\\",
		"K=fake-a\t#b\n",
		"",
	} {
		f.Add([]byte(env))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		parseEnv(data)
	})
}
