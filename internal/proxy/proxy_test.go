package proxy

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeSecret stands for the vault value: made here, stored nowhere.
const fakeSecret = "fake-real-credential-123"

// syncBuffer is a log writer a test may read while handlers still write.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// fakeAPI is an upstream that keeps a dump of each request it received.
type fakeAPI struct {
	*httptest.Server
	mu    sync.Mutex
	dumps []string
	last  *http.Request
	body  string
}

func (a *fakeAPI) calls() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.dumps)
}

// newFakeAPI starts an upstream; answer may be nil for an empty 200.
func newFakeAPI(t *testing.T, answer http.HandlerFunc) *fakeAPI {
	t.Helper()
	a := &fakeAPI{}
	a.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dump, _ := httputil.DumpRequest(r, true) // the body is restored on r
		body, _ := io.ReadAll(r.Body)
		a.mu.Lock()
		a.dumps, a.last, a.body = append(a.dumps, string(dump)), r, string(body)
		a.mu.Unlock()
		if answer != nil {
			answer(w, r)
		}
	}))
	t.Cleanup(a.Close)
	return a
}

type fixture struct {
	p        *Proxy
	url      string
	token    string
	log      *syncBuffer
	unlocked *atomic.Bool
}

// start serves a proxy for the entries of config, each resolved to
// fakeSecret, on a loopback port.
func start(t *testing.T, config string, interval time.Duration) *fixture {
	t.Helper()
	entries, err := Load(writeConfig(t, config))
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{log: &syncBuffer{}, unlocked: &atomic.Bool{}}
	f.unlocked.Store(true)
	f.p, err = New(entries, func(string) (string, error) { return fakeSecret, nil },
		Options{Unlocked: f.unlocked.Load, Interval: interval, Log: f.log})
	if err != nil {
		t.Fatal(err)
	}
	l, err := Listen("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	served := make(chan error, 1)
	go func() { served <- f.p.Serve(l) }()
	t.Cleanup(func() {
		f.p.Close()
		if err := <-served; err != nil {
			t.Errorf("Serve: %v", err)
		}
	})
	f.url, f.token = "http://"+l.Addr().String(), f.p.Token()
	return f
}

// one declares the alias fake-api for upstream, with a bearer credential.
func one(upstream string) string {
	return `{"fake-api": {"upstream": "` + upstream + `", "header": "Authorization", "value": "Bearer {{ kf://fake/value }}"}}`
}

// noFollow returns a redirect as it is, so a test sees what the proxy sent.
var noFollow = &http.Client{
	Timeout:       10 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// send does one request and returns its status, headers and body.
func send(t *testing.T, method, url, body string, headers ...string) (int, http.Header, string) {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(headers); i += 2 {
		req.Header.Add(headers[i], headers[i+1])
	}
	resp, err := noFollow.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	got, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header, string(got)
}

// raw sends a request line as written: no client cleans the target.
func raw(t *testing.T, base, method, target string, headers ...string) int {
	t.Helper()
	addr := strings.TrimPrefix(base, "http://")
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(10 * time.Second))
	fmt.Fprintf(conn, "%s %s HTTP/1.1\r\nHost: %s\r\n%s\r\n", method, target, addr, strings.Join(append(headers, "Connection: close", ""), "\r\n"))
	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatalf("%s %s: %v", method, target, err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

// US7 scenario 1: the upstream gets the real credential in the declared
// header, the rest of the request unchanged, and the client gets its answer.
func TestForwardsWithTheRealCredential(t *testing.T) {
	api := newFakeAPI(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Fake-Answer", "yes")
		w.WriteHeader(http.StatusCreated)
		io.WriteString(w, "fake-answer")
	})
	f := start(t, one(api.URL+"/base"), 0)

	status, header, body := send(t, "POST", f.url+"/fake-api/v1/chat%2Fnew?model=fake&x=a%20b;c", "fake-body",
		"Authorization", "Bearer "+f.token, "X-Fake-Extra", "kept", "X-Forwarded-For", "203.0.113.9", "Accept-Encoding", "identity")
	if status != http.StatusCreated || header.Get("X-Fake-Answer") != "yes" || body != "fake-answer" {
		t.Fatalf("answer: %d %v %q", status, header, body)
	}
	got := api.last
	if got.Method != "POST" || got.RequestURI != "/base/v1/chat%2Fnew?model=fake&x=a%20b;c" || api.body != "fake-body" {
		t.Errorf("upstream got %s %s with body %q", got.Method, got.RequestURI, api.body)
	}
	if v := got.Header.Values("Authorization"); !slices.Equal(v, []string{"Bearer " + fakeSecret}) {
		t.Errorf("upstream Authorization = %q", v)
	}
	if got.Host != strings.TrimPrefix(api.URL, "http://") {
		t.Errorf("upstream Host = %q, want its own", got.Host)
	}
	if got.Header.Get("X-Fake-Extra") != "kept" || got.Header.Get("Accept-Encoding") != "identity" {
		t.Errorf("end-to-end headers changed: %v", got.Header)
	}
	for _, name := range []string{"X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto", "Forwarded"} {
		if v, ok := got.Header[name]; ok {
			t.Errorf("upstream got %s: %q", name, v)
		}
	}
	if strings.Contains(api.dumps[0], f.token) {
		t.Error("the throwaway token reached the upstream")
	}

	// The alias alone is the upstream's base.
	if status, _, _ := send(t, "GET", f.url+"/fake-api", "", "Authorization", "Bearer "+f.token); status != http.StatusCreated || api.last.RequestURI != "/base" {
		t.Errorf("alias alone: %d, upstream got %q", status, api.last.RequestURI)
	}
}

// US7 scenario 2: without the token, or with anything else, 401 and the
// upstream is never called.
func TestRefusesAWrongOrMissingToken(t *testing.T) {
	api := newFakeAPI(t, nil)
	f := start(t, `{
		"fake-api": {"upstream": "`+api.URL+`", "header": "Authorization", "value": "Bearer {{ kf://fake/value }}"},
		"fake-key": {"upstream": "`+api.URL+`", "header": "X-Api-Key", "value": "{{ kf://fake/value }}"}
	}`, 0)
	cases := map[string][]string{
		"no header":                       nil,
		"wrong token":                     {"Authorization", "Bearer kfp_" + strings.Repeat("A", 43)},
		"the real credential":             {"Authorization", "Bearer " + fakeSecret},
		"token without the declared text": {"Authorization", f.token},
		"token with more text":            {"Authorization", "Bearer " + f.token + "x"},
		"token in another header":         {"X-Api-Key", f.token},
		"empty value":                     {"Authorization", ""},
		"a second value next to it":       {"Authorization", "Bearer " + f.token, "Authorization", "Bearer fake-other"},
	}
	for name, headers := range cases {
		if status, _, _ := send(t, "GET", f.url+"/fake-api/v1", "", headers...); status != http.StatusUnauthorized {
			t.Errorf("%s: status %d, want 401", name, status)
		}
	}
	if n := api.calls(); n != 0 {
		t.Fatalf("the upstream was called %d time(s) by refused requests", n)
	}
	// The same token opens each alias, in the header that alias declares.
	if status, _, _ := send(t, "GET", f.url+"/fake-key/v1", "", "X-Api-Key", f.token); status != http.StatusOK || api.last.Header.Get("X-Api-Key") != fakeSecret {
		t.Errorf("fake-key: status %d, upstream X-Api-Key %q", status, api.last.Header.Get("X-Api-Key"))
	}
}

// The value a client sent in the declared header never reaches the upstream,
// even when the client asks the proxy to drop that header as hop-by-hop.
func TestTheClientValueNeverReachesTheUpstream(t *testing.T) {
	api := newFakeAPI(t, nil)
	f := start(t, one(api.URL), 0)
	status := raw(t, f.url, "GET", "/fake-api/v1", "Authorization: Bearer "+f.token, "Connection: Authorization", "X-Fake-Hop: 1")
	if status != http.StatusOK || api.calls() != 1 {
		t.Fatalf("status %d, %d upstream call(s)", status, api.calls())
	}
	if v := api.last.Header.Values("Authorization"); !slices.Equal(v, []string{"Bearer " + fakeSecret}) {
		t.Errorf("upstream Authorization = %q", v)
	}
	if strings.Contains(api.dumps[0], f.token) {
		t.Errorf("the client value reached the upstream:\n%s", api.dumps[0])
	}
}

// The proxy reaches the declared upstream only, under its base path.
func TestThePathCannotLeaveTheUpstream(t *testing.T) {
	api := newFakeAPI(t, nil)
	other := newFakeAPI(t, nil)
	otherHost := strings.TrimPrefix(other.URL, "http://")
	f := start(t, one(api.URL+"/base"), 0)
	auth := "Authorization: Bearer " + f.token

	refused := []struct{ method, target string }{
		{"GET", "//" + otherHost + "/x"},
		{"GET", "http://" + otherHost + "/fake-api/x"},
		{"GET", "http://" + otherHost + "/x"},
		{"CONNECT", otherHost},
		{"GET", "/fake-api/../x"},
		{"GET", "/fake-api/v1/../../x"},
		{"GET", "/fake-api/x/.."},
		{"GET", "/fake-api/./x"},
		{"GET", "/fake-api/%2e%2e/x"},
		{"GET", "/fake-api/%2E%2E/x"},
		{"GET", "/fake-api/.%2e/x"},
		{"GET", "/fake-api/..%2fx"},
		{"GET", "/fake-api/v1%2F..%2F..%2Fx"},
		{"GET", "/fake-api/..%5Cx"},
		{"GET", `/fake-api/..\x`},
		{"GET", "/fake-api/%zz"},
	}
	for _, r := range refused {
		if status := raw(t, f.url, r.method, r.target, auth); status != http.StatusBadRequest {
			t.Errorf("%s %s: status %d, want 400", r.method, r.target, status)
		}
	}
	for _, target := range []string{"/", "/fake-other/x", "/%66ake-api/x", "/FAKE-API/x"} {
		if status := raw(t, f.url, "GET", target, auth); status != http.StatusNotFound {
			t.Errorf("GET %s: status %d, want 404", target, status)
		}
	}
	if api.calls() != 0 || other.calls() != 0 {
		t.Fatalf("refused paths made %d call(s) to the upstream and %d to another host", api.calls(), other.calls())
	}

	// What looks like a host or a dot segment, and is neither, goes to the
	// declared upstream as the client wrote it, under the base path.
	stays := map[string]string{
		"/fake-api//" + otherHost + "/x": "/base//" + otherHost + "/x",
		"/fake-api/a%2Fb/c..d/.../":      "/base/a%2Fb/c..d/.../",
		"/fake-api/":                     "/base/",
		"/fake-api?next=//" + otherHost:  "/base?next=//" + otherHost,
	}
	for target, want := range stays {
		if status := raw(t, f.url, "GET", target, auth); status != http.StatusOK || api.last.RequestURI != want {
			t.Errorf("GET %s: status %d, upstream got %q, want %q", target, status, api.last.RequestURI, want)
		}
	}
	if other.calls() != 0 {
		t.Fatalf("another host was called %d time(s)", other.calls())
	}
}

// A redirect of the upstream goes back to the client; the proxy does not
// carry the credential to its target.
func TestARedirectIsReturnedNotFollowed(t *testing.T) {
	other := newFakeAPI(t, nil)
	for _, code := range []int{http.StatusFound, http.StatusTemporaryRedirect, http.StatusPermanentRedirect} {
		api := newFakeAPI(t, func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, other.URL+"/fake-elsewhere", code)
		})
		f := start(t, one(api.URL), 0)
		status, header, _ := send(t, "POST", f.url+"/fake-api/v1", "fake-body", "Authorization", "Bearer "+f.token)
		if status != code || header.Get("Location") != other.URL+"/fake-elsewhere" {
			t.Errorf("%d: client got %d with Location %q", code, status, header.Get("Location"))
		}
	}
	if other.calls() != 0 {
		t.Fatalf("the proxy followed a redirect %d time(s)", other.calls())
	}
}

// An upstream that cannot be reached is a 502, and the answer says nothing
// of the request.
func TestAnUnreachableUpstreamIs502(t *testing.T) {
	api := newFakeAPI(t, nil)
	api.Close()
	f := start(t, one(api.URL), 0)
	status, _, body := send(t, "GET", f.url+"/fake-api/v1?q=fake-query-value", "", "Authorization", "Bearer "+f.token)
	if status != http.StatusBadGateway || body != "upstream unreachable\n" {
		t.Fatalf("status %d, body %q", status, body)
	}
}

// captureStd points the process's stdout, stderr and standard logger at a
// file until the returned function is called; it returns what they received.
func captureStd(t *testing.T) func() string {
	t.Helper()
	file, err := os.CreateTemp(t.TempDir(), "std")
	if err != nil {
		t.Fatal(err)
	}
	stdout, stderr, logTo := os.Stdout, os.Stderr, log.Writer()
	os.Stdout, os.Stderr = file, file
	log.SetOutput(file)
	return func() string {
		os.Stdout, os.Stderr = stdout, stderr
		log.SetOutput(logTo)
		got, _ := os.ReadFile(file.Name())
		file.Close()
		return string(got)
	}
}

// US7 scenario 5: one line per request with the method, the alias, the
// status and the duration; nothing else is written anywhere.
func TestTheLogHoldsNoRequestData(t *testing.T) {
	restore := captureStd(t)
	api := newFakeAPI(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/fake-cut" { // an answer cut in the middle of its body
			w.Header().Set("Content-Length", "100")
			w.Write([]byte("fake-partial"))
			// Flushed, so the client gets a part of the answer and does
			// not send its request a second time.
			rc := http.NewResponseController(w)
			rc.Flush()
			conn, _, _ := rc.Hijack()
			conn.Close()
			return
		}
		w.Header().Set("X-Fake-Echo", "fake-answer-header-value")
		io.WriteString(w, "fake-answer-body-value")
	})
	down := newFakeAPI(t, nil)
	down.Close()
	f := start(t, `{
		"fake-api": {"upstream": "`+api.URL+`", "header": "Authorization", "value": "Bearer {{ kf://fake/value }}"},
		"fake-down": {"upstream": "`+down.URL+`", "header": "Authorization", "value": "Bearer {{ kf://fake/value }}"}
	}`, 0)
	auth := []string{"Authorization", "Bearer " + f.token, "X-Fake", "fake-header-value"}

	send(t, "POST", f.url+"/fake-api/fake-path-value?q=fake-query-value", "fake-body-value", auth...)
	send(t, "GET", f.url+"/fake-api/v1?q=fake-query-value", "", "Authorization", "Bearer fake-wrong-value")
	send(t, "GET", f.url+"/fake-unknown-alias/v1?q=fake-query-value", "", auth...)
	raw(t, f.url, "GET", "/fake-api/../fake-path-value?q=fake-query-value", "Authorization: Bearer "+f.token)
	send(t, "PUT", f.url+"/fake-down/fake-path-value?q=fake-query-value", "fake-body-value", auth...)
	// The cut answer makes net/http/httputil report a copy error and abort.
	req, _ := http.NewRequest("GET", f.url+"/fake-api/fake-cut?q=fake-query-value", nil)
	req.Header.Set("Authorization", "Bearer "+f.token)
	if resp, err := noFollow.Do(req); err == nil {
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}

	// The cut answer had sent its 200 before it broke.
	want := []string{"GET - 400", "GET - 404", "GET fake-api 200", "GET fake-api 401", "POST fake-api 200", "PUT fake-down 502"}
	var lines []string
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		// A handler writes its line after its answer: wait for the last one.
		if lines = strings.Split(strings.TrimSpace(f.log.String()), "\n"); len(lines) >= len(want) {
			break
		}
	}
	f.p.Close()
	std := restore()

	line := regexp.MustCompile(`^(GET|POST|PUT) (fake-api|fake-down|-) \d{3} \d+(\.\d+)?(ms|s)$`)
	var got []string
	for _, l := range lines {
		if !line.MatchString(l) {
			t.Errorf("log line %q is not <method> <alias> <status> <duration>", l)
			continue
		}
		got = append(got, l[:strings.LastIndexByte(l, ' ')])
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("log lines: %q, want %q", got, want)
	}
	if std != "" {
		t.Errorf("something was written outside the log:\n%s", std)
	}
	for _, out := range []string{f.log.String(), std} {
		for _, secret := range []string{fakeSecret, f.token, "fake-header-value", "fake-query-value", "fake-body-value", "fake-path-value",
			"fake-wrong-value", "fake-unknown-alias", "fake-answer-header-value", "fake-answer-body-value", "Bearer", "Authorization"} {
			if strings.Contains(out, secret) {
				t.Errorf("the output holds %q:\n%s", secret, out)
			}
		}
	}
}

// erased reports whether the proxy dropped its routes and wiped the value
// held in real, a slice taken from a route before the lock.
func erased(p *Proxy, real []byte) bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.routes == nil && !slices.ContainsFunc(real, func(b byte) bool { return b != 0 })
}

// US7 scenario 3, on a request: the first accepted request after the kf
// agent stopped gets 503, the upstream is not called and the values are gone.
func TestARequestAfterTheAgentStoppedLocks(t *testing.T) {
	api := newFakeAPI(t, nil)
	f := start(t, one(api.URL), time.Hour) // the watcher stays out of this test
	real := f.p.routes["fake-api"].real
	if string(real) != "Bearer "+fakeSecret {
		t.Fatalf("the route holds %q before the lock", real)
	}
	if status, _, _ := send(t, "GET", f.url+"/fake-api/v1", "", "Authorization", "Bearer "+f.token); status != http.StatusOK {
		t.Fatalf("unlocked: status %d", status)
	}

	f.unlocked.Store(false)
	// A refused request does not probe the agent: it changes nothing.
	if status, _, _ := send(t, "GET", f.url+"/fake-api/v1", ""); status != http.StatusUnauthorized || erased(f.p, real) {
		t.Fatalf("request without the token: status %d, erased %v", status, erased(f.p, real))
	}
	status, _, body := send(t, "GET", f.url+"/fake-api/v1", "", "Authorization", "Bearer "+f.token)
	if status != http.StatusServiceUnavailable || body != LockedBody+"\n" {
		t.Fatalf("after the agent stopped: status %d, body %q", status, body)
	}
	if !erased(f.p, real) {
		t.Fatalf("the proxy still holds the value: %q", real)
	}
	if api.calls() != 1 {
		t.Fatalf("the upstream was called %d time(s), want the one before the lock", api.calls())
	}

	// The lock is final, whoever asks and even if an agent answers again.
	f.unlocked.Store(true)
	for name, headers := range map[string][]string{"with the token": {"Authorization", "Bearer " + f.token}, "without": nil} {
		if status, _, body := send(t, "GET", f.url+"/fake-other/../x", "", headers...); status != http.StatusServiceUnavailable || body != LockedBody+"\n" {
			t.Errorf("%s: status %d, body %q", name, status, body)
		}
	}
}

// US7 scenario 3, with no request at all: the watcher erases the values
// within its interval after the kf agent stopped.
func TestTheWatcherLocksWithoutARequest(t *testing.T) {
	api := newFakeAPI(t, nil)
	f := start(t, one(api.URL), 10*time.Millisecond)
	real := f.p.routes["fake-api"].real
	time.Sleep(50 * time.Millisecond) // several probes pass while the agent answers
	if erased(f.p, real) {
		t.Fatal("the watcher locked an unlocked proxy")
	}

	f.unlocked.Store(false)
	deadline := time.Now().Add(5 * time.Second) // the contract allows 10
	for !erased(f.p, real) {
		if time.Now().After(deadline) {
			t.Fatal("the values are still held 5 seconds after the agent stopped")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if status, _, body := send(t, "GET", f.url+"/fake-api/v1", "", "Authorization", "Bearer "+f.token); status != http.StatusServiceUnavailable || body != LockedBody+"\n" {
		t.Fatalf("status %d, body %q", status, body)
	}
	if api.calls() != 0 {
		t.Fatalf("the upstream was called %d time(s)", api.calls())
	}
}

// A streamed answer reaches the client as the upstream writes it: the second
// event is only written once the client has read the first.
func TestAStreamedAnswerArrivesChunkByChunk(t *testing.T) {
	firstRead := make(chan struct{})
	api := newFakeAPI(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: fake-one\n\n")
		http.NewResponseController(w).Flush()
		select {
		case <-firstRead:
			io.WriteString(w, "data: fake-two\n\n")
		case <-r.Context().Done():
		}
	})
	f := start(t, one(api.URL), 0)
	req, _ := http.NewRequest("GET", f.url+"/fake-api/v1/stream", nil)
	req.Header.Set("Authorization", "Bearer "+f.token)
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Errorf("Content-Type = %q", ct)
	}

	events := make(chan string)
	go func() {
		defer close(events)
		r := bufio.NewReader(resp.Body)
		for {
			event, err := r.ReadString('\n')
			if err != nil {
				return
			}
			if blank, _ := r.ReadString('\n'); blank != "\n" {
				return
			}
			events <- event
		}
	}()
	select {
	case event := <-events:
		if event != "data: fake-one\n" {
			t.Fatalf("first event %q", event)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the first event did not arrive while the answer was still open: the proxy buffers")
	}
	close(firstRead)
	if event := <-events; event != "data: fake-two\n" {
		t.Fatalf("second event %q", event)
	}
}

func TestListenRefusesANonLoopbackAddress(t *testing.T) {
	for _, addr := range []string{"0.0.0.0:0", ":0", "[::]:0", "192.0.2.1:0", "fake.example:0", "127.0.0.1", ""} {
		l, err := Listen(addr)
		if err == nil {
			l.Close()
			t.Errorf("Listen(%q) accepted", addr)
		} else if !strings.Contains(err.Error(), "not a loopback address") {
			t.Errorf("Listen(%q): %v", addr, err)
		}
	}
	l, err := Listen("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if a := l.Addr().(*net.TCPAddr); !a.IP.IsLoopback() || a.Port == 0 {
		t.Fatalf("listening on %v", a)
	}
}

func TestNewMakesOneRandomTokenPerRun(t *testing.T) {
	entries, err := Load(writeConfig(t, one("https://fake.example")))
	if err != nil {
		t.Fatal(err)
	}
	resolve := func(string) (string, error) { return fakeSecret, nil }
	o := Options{Unlocked: func() bool { return true }}
	a, errA := New(entries, resolve, o)
	b, errB := New(entries, resolve, o)
	if errA != nil || errB != nil {
		t.Fatal(errA, errB)
	}
	if !regexp.MustCompile(`^kfp_[A-Za-z0-9_-]{43}$`).MatchString(a.Token()) || a.Token() == b.Token() {
		t.Fatalf("tokens %q and %q", a.Token(), b.Token())
	}
	if _, err := New(entries, resolve, Options{}); err == nil {
		t.Fatal("a proxy without an unlock probe was accepted")
	}
}

// A reference that does not resolve, or resolves to something a header
// cannot carry, names its alias and never a value.
func TestNewNamesTheAliasOfABadReference(t *testing.T) {
	entries, err := Load(writeConfig(t, one("https://fake.example")))
	if err != nil {
		t.Fatal(err)
	}
	o := Options{Unlocked: func() bool { return true }}
	cases := map[string]func(string) (string, error){
		"missing item":    func(ref string) (string, error) { return "", errors.New(ref + `: no item named "fake"`) },
		"empty value":     func(string) (string, error) { return "", nil },
		"with line break": func(string) (string, error) { return fakeSecret + "\n", nil },
	}
	for name, resolve := range cases {
		p, err := New(entries, resolve, o)
		if err == nil || p != nil {
			t.Errorf("%s: accepted", name)
			continue
		}
		if msg := err.Error(); !strings.Contains(msg, `"fake-api"`) || !strings.Contains(msg, "kf://fake/value") || strings.Contains(msg, fakeSecret) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}
