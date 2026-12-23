package main

import (
	"bytes"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"keyfold/internal/agent"
	"keyfold/internal/kftest"
	"keyfold/internal/vault"
)

// fakeProxySecret stands for the credential of an upstream: made here.
const fakeProxySecret = "fake-upstream-credential-123"

// proxyOutput is a stderr a test may read while the proxy still writes.
type proxyOutput struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (o *proxyOutput) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.b.Write(p)
}

func (o *proxyOutput) String() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.b.String()
}

// proxyUpstream is a fake API that keeps a dump of each request it received.
type proxyUpstream struct {
	*httptest.Server
	mu    sync.Mutex
	dumps []string
}

func (u *proxyUpstream) seen() []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]string(nil), u.dumps...)
}

func newProxyUpstream(t *testing.T) *proxyUpstream {
	t.Helper()
	u := &proxyUpstream{}
	u.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dump, _ := httputil.DumpRequest(r, true)
		u.mu.Lock()
		u.dumps = append(u.dumps, string(dump))
		u.mu.Unlock()
		io.WriteString(w, "fake-answer")
	}))
	t.Cleanup(u.Close)
	return u
}

// proxyVault starts a vault holding the credential, a fake upstream and a
// proxy.json that declares it as fake-api, in a new config directory.
func proxyVault(t *testing.T) (server string, up *proxyUpstream) {
	t.Helper()
	server, _, _ = kftest.SetupVault(t)
	kftest.StoreItem(t, server, vault.Item{Name: "fake-api-key", Kind: "token", Value: fakeProxySecret})
	up = newProxyUpstream(t)
	proxyConfig(t, `{"fake-api": {"upstream": "`+up.URL+`/base", "header": "Authorization", "value": "Bearer {{ kf://fake-api-key/value }}"}}`, 0o600)
	return server, up
}

// proxyConfig points the config directory at a new one; a non-empty content
// is written there as proxy.json with mode.
func proxyConfig(t *testing.T, content string, mode os.FileMode) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("HOME", home)
	if content == "" {
		return
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "keyfold", "proxy.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil { // chmod: WriteFile applies the umask
		t.Fatal(err)
	}
}

// servingProxy is a `kf proxy` without a command, run in this process.
type servingProxy struct {
	stdout string // what it printed before serving
	base   string // KF_PROXY_FAKE_API
	token  string // KF_PROXY_TOKEN
	stderr *proxyOutput
	exit   chan int
	stop   func() int // sends SIGINT and returns the exit code
}

// serveProxy runs `kf proxy` and waits until it has printed its addresses.
func serveProxy(t *testing.T, server string) *servingProxy {
	t.Helper()
	in, out := kftest.FileWith(t, ""), kftest.FileWith(t, "")
	sp := &servingProxy{stderr: &proxyOutput{}, exit: make(chan int, 1)}
	go func() { sp.exit <- run([]string{"-server", server, "proxy"}, in, out, sp.stderr) }()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		select {
		case code := <-sp.exit:
			t.Fatalf("kf proxy exited %d before serving: %s", code, sp.stderr)
		default:
		}
		got, _ := os.ReadFile(out.Name())
		if sp.stdout = string(got); strings.Contains(sp.stdout, "KF_PROXY_TOKEN=") && strings.HasSuffix(sp.stdout, "\n") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("kf proxy printed %q and no token after 10 seconds: %s", got, sp.stderr)
		}
	}
	for _, line := range strings.Split(strings.TrimSpace(sp.stdout), "\n") {
		switch name, value, _ := strings.Cut(line, "="); name {
		case "KF_PROXY_FAKE_API":
			sp.base = value
		case "KF_PROXY_TOKEN":
			sp.token = value
		}
	}
	var once sync.Once
	code := -1
	sp.stop = func() int {
		once.Do(func() {
			// The addresses are printed after the signal handler is set:
			// the signal stops the proxy, not the test binary.
			if err := syscall.Kill(syscall.Getpid(), syscall.SIGINT); err != nil {
				t.Fatal(err)
			}
			code = <-sp.exit
		})
		return code
	}
	t.Cleanup(func() { sp.stop() })
	return sp
}

// proxyClient returns a redirect as it is and keeps no connection open.
var proxyClient = &http.Client{
	Timeout:       10 * time.Second,
	Transport:     &http.Transport{DisableKeepAlives: true},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func proxyRequest(t *testing.T, method, url, body string, headers ...string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(headers); i += 2 {
		req.Header.Add(headers[i], headers[i+1])
	}
	resp, err := proxyClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	got, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(got)
}

// US7 scenario 1: a client that holds the throwaway token gets the
// upstream's answer, and the upstream got the vault value.
func TestProxyAddsTheCredential(t *testing.T) {
	server, up := proxyVault(t)
	sp := serveProxy(t, server)
	if !regexp.MustCompile(`^KF_PROXY_FAKE_API=http://127\.0\.0\.1:\d+/fake-api\nKF_PROXY_TOKEN=kfp_[A-Za-z0-9_-]{43}\n$`).MatchString(sp.stdout) {
		t.Fatalf("stdout: %q", sp.stdout)
	}

	status, body := proxyRequest(t, "POST", sp.base+"/v1/chat?model=fake", "fake-body", "Authorization", "Bearer "+sp.token)
	if status != http.StatusOK || body != "fake-answer" {
		t.Fatalf("client got %d %q: %s", status, body, sp.stderr)
	}
	seen := up.seen()
	if len(seen) != 1 {
		t.Fatalf("the upstream got %d request(s)", len(seen))
	}
	for _, want := range []string{"POST /base/v1/chat?model=fake HTTP/1.1\r\n", "\r\nAuthorization: Bearer " + fakeProxySecret + "\r\n", "\r\nHost: " + strings.TrimPrefix(up.URL, "http://") + "\r\n", "\r\n\r\nfake-body"} {
		if !strings.Contains(seen[0], want) {
			t.Errorf("the upstream request lacks %q:\n%s", want, seen[0])
		}
	}
	if strings.Contains(seen[0], sp.token) || strings.Contains(seen[0], "X-Forwarded") {
		t.Errorf("the upstream got the token or a forwarding header:\n%s", seen[0])
	}

	if code := sp.stop(); code != 0 {
		t.Fatalf("exit %d after SIGINT: %s", code, sp.stderr)
	}
	if conn, err := net.Dial("tcp", strings.TrimSuffix(strings.TrimPrefix(sp.base, "http://"), "/fake-api")); err == nil {
		conn.Close()
		t.Fatal("the proxy still listens after it stopped")
	}
}

// US7 scenario 2: without the token, 401 and the upstream is not called.
func TestProxyRefusesARequestWithoutTheToken(t *testing.T) {
	server, up := proxyVault(t)
	sp := serveProxy(t, server)
	for name, headers := range map[string][]string{
		"no header":           nil,
		"wrong token":         {"Authorization", "Bearer kfp_" + strings.Repeat("A", 43)},
		"the real credential": {"Authorization", "Bearer " + fakeProxySecret},
	} {
		if status, _ := proxyRequest(t, "GET", sp.base+"/v1", "", headers...); status != http.StatusUnauthorized {
			t.Errorf("%s: status %d, want 401", name, status)
		}
	}
	if n := len(up.seen()); n != 0 {
		t.Fatalf("the upstream was called %d time(s)", n)
	}
}

// US7 scenario 3: after kf lock, every request gets 503 at once, well within
// the 10 seconds allowed. The erasure of the values and the watcher that
// needs no request are tested in internal/proxy.
func TestProxyAnswers503AfterLock(t *testing.T) {
	server, up := proxyVault(t)
	sp := serveProxy(t, server)
	auth := []string{"Authorization", "Bearer " + sp.token}
	if status, _ := proxyRequest(t, "GET", sp.base+"/v1", "", auth...); status != http.StatusOK {
		t.Fatalf("unlocked: status %d: %s", status, sp.stderr)
	}

	var stderr bytes.Buffer
	if code := run([]string{"-server", server, "lock"}, kftest.FileWith(t, ""), kftest.FileWith(t, ""), &stderr); code != 0 {
		t.Fatalf("lock: exit %d: %s", code, stderr.String())
	}
	const want = "vault locked: run kf unlock, then restart kf proxy\n"
	// The first request that carries the token finds the agent gone; from
	// then on the answer is the same for everybody.
	for _, headers := range [][]string{auth, auth, nil, {"Authorization", "Bearer fake-wrong-value"}} {
		if status, body := proxyRequest(t, "GET", sp.base+"/v1", "", headers...); status != http.StatusServiceUnavailable || body != want {
			t.Errorf("request with %d header value(s): status %d, body %q", len(headers)/2, status, body)
		}
	}
	if n := len(up.seen()); n != 1 {
		t.Fatalf("the upstream was called %d time(s), want the one before the lock", n)
	}
	if code := sp.stop(); code != 0 {
		t.Fatalf("exit %d: %s", code, sp.stderr)
	}
}

// TestProxyChildCommand is not a test: it is the command that
// TestProxyGivesTheCommandTheTokenOnly starts through kf proxy. It prints its
// environment, calls the upstream through the proxy and exits 7.
func TestProxyChildCommand(t *testing.T) {
	if os.Getenv("KF_PROXY_TEST_CHILD") != "1" {
		return
	}
	for _, kv := range os.Environ() {
		fmt.Println("ENV " + kv)
	}
	req, _ := http.NewRequest("GET", os.Getenv("KF_PROXY_FAKE_API")+"/v1", nil)
	req.Header.Set("Authorization", "Bearer "+os.Getenv("KF_PROXY_TOKEN"))
	resp, err := proxyClient.Do(req)
	if err != nil {
		fmt.Println("ANSWER", err)
		os.Exit(1)
	}
	body, _ := io.ReadAll(resp.Body)
	fmt.Printf("ANSWER %d %s\n", resp.StatusCode, body)
	os.Exit(7)
}

// US7 scenario 4: the command finds the local address and the throwaway
// token in its environment, uses the upstream with them and never holds the
// vault value. kf proxy exits with the command's code.
func TestProxyGivesTheCommandTheTokenOnly(t *testing.T) {
	server, up := proxyVault(t)
	t.Setenv("KF_PROXY_TEST_CHILD", "1")
	out, stderr := kftest.FileWith(t, ""), &proxyOutput{}
	code := run([]string{"-server", server, "proxy", "--", os.Args[0], "-test.run=^TestProxyChildCommand$"}, kftest.FileWith(t, ""), out, stderr)
	if code != 7 {
		t.Fatalf("exit %d, want the command's 7: %s", code, stderr)
	}
	got, _ := os.ReadFile(out.Name())
	stdout := string(got)
	addr := regexp.MustCompile(`(?m)^ENV KF_PROXY_FAKE_API=http://(127\.0\.0\.1:\d+)/fake-api$`).FindStringSubmatch(stdout)
	if addr == nil || !regexp.MustCompile(`(?m)^ENV KF_PROXY_TOKEN=kfp_[A-Za-z0-9_-]{43}$`).MatchString(stdout) {
		t.Fatalf("the command's environment lacks the address or the token:\n%s", stdout)
	}
	if !strings.Contains(stdout, "ANSWER 200 fake-answer\n") {
		t.Errorf("the command did not get the upstream's answer:\n%s", stdout)
	}
	// kf proxy itself prints nothing with a command, and the command saw no
	// vault value.
	for _, line := range strings.Split(strings.TrimSpace(stdout), "\n") {
		if !strings.HasPrefix(line, "ENV ") && !strings.HasPrefix(line, "ANSWER ") {
			t.Errorf("stdout line not written by the command: %q", line)
		}
	}
	if strings.Contains(stdout, fakeProxySecret) || strings.Contains(stderr.String(), fakeProxySecret) {
		t.Error("the vault value reached the command or stderr")
	}
	// The command owns the terminal (an agent's full screen interface): a
	// request line written there would land in the middle of its display.
	if strings.Contains(stderr.String(), "GET fake-api") {
		t.Errorf("kf proxy wrote a request line on the command's terminal: %q", stderr.String())
	}
	if seen := up.seen(); len(seen) != 1 || !strings.Contains(seen[0], "\r\nAuthorization: Bearer "+fakeProxySecret+"\r\n") {
		t.Errorf("the upstream got: %q", seen)
	}
	// The proxy stops with the command.
	if conn, err := net.Dial("tcp", addr[1]); err == nil {
		conn.Close()
		t.Error("the proxy still listens after the command ended")
	}
}

// US7 scenario 5: stdout holds the addresses and the token, stderr one line
// per request; no vault value, header, query string, path or body is written
// anywhere, by kf or by the packages it uses.
func TestProxyWritesNoRequestData(t *testing.T) {
	server, _ := proxyVault(t)
	// Whatever writes to the process's own streams or logger is caught too.
	std, err := os.CreateTemp(t.TempDir(), "std")
	if err != nil {
		t.Fatal(err)
	}
	stdout, stderr, logTo := os.Stdout, os.Stderr, log.Writer()
	os.Stdout, os.Stderr = std, std
	log.SetOutput(std)
	restore := func() {
		os.Stdout, os.Stderr = stdout, stderr
		log.SetOutput(logTo)
	}
	defer restore()

	sp := serveProxy(t, server)
	auth := []string{"Authorization", "Bearer " + sp.token, "X-Fake", "fake-header-value"}
	proxyRequest(t, "POST", sp.base+"/fake-path-value?q=fake-query-value", "fake-body-value", auth...)
	proxyRequest(t, "GET", sp.base+"/fake-path-value?q=fake-query-value", "", "Authorization", "Bearer fake-wrong-value")
	proxyRequest(t, "GET", strings.TrimSuffix(sp.base, "/fake-api")+"/fake-unknown-alias/v1?q=fake-query-value", "", auth...)
	proxyRequest(t, "GET", sp.base+"/%2e%2e/fake-path-value?q=fake-query-value", "", auth...)

	want := []string{"POST fake-api 200", "GET fake-api 401", "GET - 404", "GET - 400"}
	var lines []string
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		// A handler writes its line after its answer: wait for the last one.
		if lines = strings.Split(strings.TrimSpace(sp.stderr.String()), "\n"); len(lines) >= len(want) {
			break
		}
	}
	if code := sp.stop(); code != 0 {
		t.Fatalf("exit %d: %s", code, sp.stderr)
	}
	restore()
	// The test vault runs in this process and logs its own requests there,
	// at any level and for any path: another program of the machine that
	// probes local ports gets a 404 from it, logged as a warning.
	all, _ := os.ReadFile(std.Name())
	leaked := regexp.MustCompile(`(?m)^.* (INFO|WARN|ERROR) http request method=\S+ path=\S+ status=.*\n`).ReplaceAll(all, nil)

	// A handler writes its line after its answer, so the line of one request
	// can land after the line of the next: the lines are compared as a set.
	line := regexp.MustCompile(`^((GET|POST) (fake-api|-) \d{3}) \d+(\.\d+)?(ms|s)$`)
	var got []string
	for i, l := range lines {
		m := line.FindStringSubmatch(l)
		if m == nil {
			t.Errorf("stderr line %d is %q, want method, alias, status and a duration", i, l)
			continue
		}
		got = append(got, m[1])
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("stderr lines: %q, want %q:\n%s", got, want, sp.stderr)
	}
	if len(leaked) != 0 {
		t.Errorf("something was written outside kf's stdout and stderr:\n%s", leaked)
	}
	for name, output := range map[string]string{"stdout": sp.stdout, "stderr": sp.stderr.String(), "the process streams": string(all)} {
		for _, secret := range []string{fakeProxySecret, "fake-header-value", "fake-query-value", "fake-body-value", "fake-path-value",
			"fake-wrong-value", "fake-unknown-alias", "fake-answer", "Bearer", "Authorization"} {
			if strings.Contains(output, secret) {
				t.Errorf("%s holds %q:\n%s", name, secret, output)
			}
		}
	}
	// The throwaway token is announced on stdout and nowhere else.
	if strings.Contains(sp.stderr.String(), sp.token) || bytes.Contains(all, []byte(sp.token)) {
		t.Error("the token was written outside stdout")
	}
}

// Every error at start exits 1 before anything is printed or served, and
// names the alias, never a value.
func TestProxyRefusesToStart(t *testing.T) {
	server, up := proxyVault(t)
	entry := func(upstream, ref string) string {
		return `{"fake-api": {"upstream": "` + upstream + `", "header": "Authorization", "value": "Bearer {{ ` + ref + ` }}"}}`
	}
	valid := entry(up.URL, "kf://fake-api-key/value")
	cases := []struct {
		name, config string
		mode         os.FileMode
		args         []string
		want         string
	}{
		{"no proxy.json", "", 0o600, nil, "no proxy file"},
		{"proxy.json writable by the group", valid, 0o620, nil, "writable by group or others"},
		{"proxy.json writable by others", valid, 0o602, nil, "writable by group or others"},
		{"plain http upstream on a network", entry("http://fake.example", "kf://fake-api-key/value"), 0o600, nil, `entry "fake-api": upstream must be an https:// URL`},
		{"reference to a missing item", entry(up.URL, "kf://fake-missing/value"), 0o600, nil, `proxy entry "fake-api": kf://fake-missing/value: no item named`},
		{"reference to a missing field", entry(up.URL, "kf://fake-api-key/fake-field"), 0o600, nil, `proxy entry "fake-api": kf://fake-api-key/fake-field: the item has no field`},
		{"reference to an empty field", entry(up.URL, "kf://fake-api-key/username"), 0o600, nil, `proxy entry "fake-api": kf://fake-api-key/username is empty`},
		{"listen on every interface", valid, 0o600, []string{"-listen", "0.0.0.0:0"}, "not a loopback address"},
		{"listen on a network address", valid, 0o600, []string{"-listen", "192.0.2.1:0"}, "not a loopback address"},
		{"command that cannot be started", valid, 0o600, []string{"--", filepath.Join(t.TempDir(), "fake-no-such-command")}, "fake-no-such-command"},
	}
	check := func(name, want string, args []string) {
		t.Helper()
		out, stderr := kftest.FileWith(t, ""), &proxyOutput{}
		code := run(append([]string{"-server", server, "proxy"}, args...), kftest.FileWith(t, ""), out, stderr)
		if code != 1 || !strings.Contains(stderr.String(), want) {
			t.Errorf("%s: exit %d, stderr %q, want exit 1 and %q", name, code, stderr, want)
		}
		if printed, _ := os.ReadFile(out.Name()); len(printed) != 0 {
			t.Errorf("%s: printed %q", name, printed)
		}
		if strings.Contains(stderr.String(), fakeProxySecret) {
			t.Errorf("%s: stderr holds the vault value", name)
		}
	}
	for _, tc := range cases {
		proxyConfig(t, tc.config, tc.mode)
		check(tc.name, tc.want, tc.args)
	}

	// Last, since it stops the agent: a locked vault.
	proxyConfig(t, valid, 0o600)
	if err := agent.Lock(server); err != nil {
		t.Fatal(err)
	}
	check("vault locked", "no running agent: run kf unlock", nil)
	if n := len(up.seen()); n != 0 {
		t.Fatalf("the upstream was called %d time(s)", n)
	}
}

// An item this kf cannot read does not stop the proxy: it serves the
// readable ones and warns as the other commands do.
func TestProxySkipsAnUnreadableItem(t *testing.T) {
	server, st, _ := kftest.SetupVault(t)
	kftest.StoreItem(t, server, vault.Item{Name: "fake-api-key", Kind: "token", Value: fakeProxySecret})
	const damaged = "000000000000000000000000000000dd"
	if err := st.Put(damaged, []byte("not an age file"), ""); err != nil {
		t.Fatal(err)
	}
	proxyConfig(t, `{"fake-api": {"upstream": "https://fake.example", "header": "Authorization", "value": "Bearer {{ kf://fake-api-key/value }}"}}`, 0o600)
	stderr := &proxyOutput{}
	code := run([]string{"-server", server, "proxy", "--", "sh", "-c", "exit 0"}, kftest.FileWith(t, ""), kftest.FileWith(t, ""), stderr)
	if code != 0 || !strings.Contains(stderr.String(), "cannot be read") || !strings.Contains(stderr.String(), damaged) {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
}
