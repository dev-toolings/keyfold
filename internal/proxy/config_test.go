package proxy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeConfig writes content as a proxy.json only its owner can write.
func writeConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "proxy.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestConfigLoadsTheContractExample(t *testing.T) {
	path := writeConfig(t, `{
		"openai": {"upstream": "https://api.openai.com", "header": "Authorization", "value": "Bearer {{ kf://openai-key/value }}"},
		"fake-local": {"upstream": "http://127.0.0.1:9000/base/v1/", "header": "x-api-key", "value": "{{kf://fake site (2)/token}}"}
	}`)
	entries, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || entries[0].Alias != "fake-local" || entries[1].Alias != "openai" {
		t.Fatalf("entries: %+v", entries)
	}
	local, openai := entries[0], entries[1]
	if openai.Upstream.String() != "https://api.openai.com" || openai.Header != "Authorization" ||
		openai.Ref != "kf://openai-key/value" || openai.Value("fake") != "Bearer fake" {
		t.Errorf("openai: %+v", openai)
	}
	// The header name is canonical, the base path loses its last slash and a
	// name may hold spaces, as in kf inject.
	if local.Upstream.String() != "http://127.0.0.1:9000/base/v1" || local.Header != "X-Api-Key" ||
		local.Ref != "kf://fake site (2)/token" || local.Value("fake") != "fake" {
		t.Errorf("fake-local: %+v", local)
	}
}

func TestConfigPathIsNextToSourcesJSON(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("HOME", dir)
	got, err := Path()
	want, _ := os.UserConfigDir()
	if err != nil || got != filepath.Join(want, "keyfold", "proxy.json") {
		t.Fatalf("Path() = %q, %v", got, err)
	}
}

func TestConfigRefusesAMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "proxy.json")
	_, err := Load(path)
	if err == nil || !strings.Contains(err.Error(), "no proxy file") || !strings.Contains(err.Error(), path) {
		t.Fatalf("err = %v", err)
	}
}

func TestConfigRefusesAFileOthersCanWrite(t *testing.T) {
	const valid = `{"fake-api": {"upstream": "https://fake.example", "header": "Authorization", "value": "Bearer {{ kf://fake/value }}"}}`
	for _, mode := range []os.FileMode{0o620, 0o602, 0o666, 0o660} {
		path := writeConfig(t, valid)
		if err := os.Chmod(path, mode); err != nil { // chmod: WriteFile applies the umask
			t.Fatal(err)
		}
		if _, err := Load(path); err == nil || !strings.Contains(err.Error(), "writable by group or others") {
			t.Errorf("mode %o: err = %v", mode, err)
		}
	}
	for _, mode := range []os.FileMode{0o600, 0o644, 0o400} {
		path := writeConfig(t, valid)
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); err != nil {
			t.Errorf("mode %o: err = %v", mode, err)
		}
	}
}

func TestConfigRefusesInvalidEntries(t *testing.T) {
	const fakeSecret = "fake-literal-secret-123"
	ok := map[string]string{"upstream": "https://fake.example", "header": "Authorization", "value": "Bearer {{ kf://fake/value }}"}
	entry := func(alias, field, value string) string {
		e := map[string]string{}
		for k, v := range ok {
			e[k] = v
		}
		e[field] = value
		return `{"` + alias + `": {"upstream": "` + e["upstream"] + `", "header": "` + e["header"] + `", "value": "` + e["value"] + `"}}`
	}
	cases := []struct {
		name, content, reason string
	}{
		{"upper case alias", entry("Fake", "header", "Authorization"), "an alias takes"},
		{"alias with an underscore", entry("fake_api", "header", "Authorization"), "an alias takes"},
		{"empty alias", entry("", "header", "Authorization"), "an alias takes"},
		{"alias of 33 characters", entry(strings.Repeat("a", 33), "header", "Authorization"), "an alias takes"},
		{"alias token", entry("token", "header", "Authorization"), "KF_PROXY_TOKEN"},
		{"plain http on a network", entry("fake", "upstream", "http://fake.example"), "plain http is only accepted for a loopback address"},
		{"http on a name that only starts like loopback", entry("fake", "upstream", "http://127.0.0.1.fake.example"), "plain http"},
		{"another scheme", entry("fake", "upstream", "ftp://fake.example"), "must be an https:// URL"},
		{"no scheme", entry("fake", "upstream", "fake.example"), "upstream must be https://host"},
		{"no host", entry("fake", "upstream", "https:///base"), "upstream must be https://host"},
		{"empty upstream", entry("fake", "upstream", ""), "upstream must be https://host"},
		{"query", entry("fake", "upstream", "https://fake.example/?key=fake"), "user info, a query or a fragment"},
		{"fragment", entry("fake", "upstream", "https://fake.example/#frag"), "user info, a query or a fragment"},
		{"user info", entry("fake", "upstream", "https://fake-user:"+fakeSecret+"@fake.example"), "user info, a query or a fragment"},
		{"base path with ..", entry("fake", "upstream", "https://fake.example/a/../b"), "base path must be plain"},
		{"base path with an escape", entry("fake", "upstream", "https://fake.example/a%2Fb"), "base path must be plain"},
		{"header with a space", entry("fake", "header", "Bad Header"), "one HTTP header name"},
		{"header with a colon", entry("fake", "header", "Authorization:"), "one HTTP header name"},
		{"empty header", entry("fake", "header", ""), "one HTTP header name"},
		{"host header", entry("fake", "header", "host"), "cannot carry a credential"},
		{"connection header", entry("fake", "header", "Connection"), "cannot carry a credential"},
		{"no placeholder", entry("fake", "value", "Bearer "+fakeSecret), "exactly one {{ kf://name/field }}"},
		{"two placeholders", entry("fake", "value", "{{ kf://a/value }}:{{ kf://b/value }}"), "exactly one {{ kf://name/field }}"},
		{"placeholder of another scheme", entry("fake", "value", "Bearer {{ op://fake/value }}"), "exactly one {{ kf://name/field }}"},
		{"line break in the value", entry("fake", "value", `Bearer {{ kf://fake/value }}\r\nX-Evil: 1`), "text a header can carry"},
		{"space at the end of the value", entry("fake", "value", "Bearer {{ kf://fake/value }} "), "text a header can carry"},
	}
	for _, tc := range cases {
		_, err := Load(writeConfig(t, tc.content))
		if err == nil || !strings.Contains(err.Error(), tc.reason) {
			t.Errorf("%s: err = %v, want %q", tc.name, err, tc.reason)
			continue
		}
		// A secret typed in the file by mistake is never repeated.
		if strings.Contains(err.Error(), fakeSecret) {
			t.Errorf("%s: the error repeats the file content: %v", tc.name, err)
		}
	}

	for name, content := range map[string]string{"not JSON": "{", "no entry": "{}", "wrong type": `{"fake": {"upstream": 1}}`} {
		if _, err := Load(writeConfig(t, content)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestConfigNamesEveryInvalidEntry(t *testing.T) {
	path := writeConfig(t, `{
		"fake-good": {"upstream": "https://fake.example", "header": "Authorization", "value": "Bearer {{ kf://fake/value }}"},
		"fake-http": {"upstream": "http://fake.example", "header": "Authorization", "value": "Bearer {{ kf://fake/value }}"},
		"fake-value": {"upstream": "https://fake.example", "header": "Authorization", "value": "Bearer fake"}
	}`)
	entries, err := Load(path)
	if err == nil || entries != nil {
		t.Fatalf("entries = %v, err = %v", entries, err)
	}
	msg := err.Error()
	if !strings.Contains(msg, `entry "fake-http"`) || !strings.Contains(msg, `entry "fake-value"`) || strings.Contains(msg, `"fake-good"`) {
		t.Fatalf("err = %v", err)
	}
}

func TestConfigAcceptsHTTPOnLoopbackOnly(t *testing.T) {
	for _, upstream := range []string{"http://127.0.0.1:8080", "http://localhost:8080/base", "http://[::1]:8080", "https://fake.example:8443/v1"} {
		path := writeConfig(t, `{"fake": {"upstream": "`+upstream+`", "header": "X-Api-Key", "value": "{{ kf://fake/value }}"}}`)
		if _, err := Load(path); err != nil {
			t.Errorf("%s: %v", upstream, err)
		}
	}
}
