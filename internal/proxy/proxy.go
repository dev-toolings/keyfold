package proxy

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"time"

	"keyfold/internal/hosts"
)

// LockedBody is what every request gets once the kf agent stopped answering.
const LockedBody = "vault locked: run kf unlock, then restart kf proxy"

// Options are the parts of a proxy its caller chooses.
type Options struct {
	// Unlocked reports whether the kf agent still answers. It is called on
	// each accepted request and by Watch.
	Unlocked func() bool
	// Interval is the time between two calls of Unlocked by Watch; zero
	// means 5 seconds.
	Interval time.Duration
	// Log receives one line per request: method, alias, status, duration.
	Log io.Writer
}

// route is an entry ready to serve.
type route struct {
	upstream *url.URL
	header   string
	want     []byte // the declared value with the token: what a client sends
	real     []byte // the declared value with the credential: what the upstream gets
}

// Proxy forwards requests for /<alias>/<rest> to the upstream of the alias.
type Proxy struct {
	token     string
	unlocked  func() bool
	interval  time.Duration
	transport *http.Transport
	server    *http.Server
	done      chan struct{} // closed by Close
	closing   sync.Once

	logMu sync.Mutex
	log   io.Writer

	mu     sync.RWMutex
	routes map[string]*route // nil once locked
}

// silent drops what net/http would log on its own: such a line can quote a
// request.
var silent = log.New(io.Discard, "", 0)

// New resolves the reference of each entry and returns a proxy with a fresh
// token. An entry whose reference does not resolve is named by its alias.
func New(entries []Entry, resolve func(ref string) (string, error), o Options) (*Proxy, error) {
	if o.Unlocked == nil {
		return nil, errors.New("proxy: no unlock probe")
	}
	b := make([]byte, 32)
	rand.Read(b)
	p := &Proxy{
		token:    "kfp_" + base64.RawURLEncoding.EncodeToString(b),
		unlocked: o.Unlocked,
		interval: o.Interval,
		log:      o.Log,
		done:     make(chan struct{}),
		routes:   map[string]*route{},
	}
	if p.interval <= 0 {
		p.interval = 5 * time.Second
	}
	if p.log == nil {
		p.log = io.Discard
	}
	for _, e := range entries {
		v, err := resolve(e.Ref)
		if err != nil {
			return nil, fmt.Errorf("proxy entry %q: %w", e.Alias, err)
		}
		if v == "" {
			return nil, fmt.Errorf("proxy entry %q: %s is empty", e.Alias, e.Ref)
		}
		if !validHeaderValue(v) {
			return nil, fmt.Errorf("proxy entry %q: %s holds a character a header cannot carry (a line break?)", e.Alias, e.Ref)
		}
		p.routes[e.Alias] = &route{upstream: e.Upstream, header: e.Header, want: []byte(e.Value(p.token)), real: []byte(e.Value(v))}
	}
	// The answer goes back as it arrives: no transparent decompression. The
	// transport never follows a redirect.
	p.transport = http.DefaultTransport.(*http.Transport).Clone()
	p.transport.DisableCompression = true
	p.server = &http.Server{Handler: p, ErrorLog: silent, ReadHeaderTimeout: 10 * time.Second}
	return p, nil
}

// Token returns the throwaway token of this run: "kfp_" and 43 base64url
// characters. It is not a vault value and is useless once the proxy stops.
func (p *Proxy) Token() string { return p.token }

// Listen listens on addr, which must be a loopback address.
func Listen(addr string) (net.Listener, error) {
	refused := fmt.Errorf("listen address %q is not a loopback address such as 127.0.0.1:0", addr)
	host, _, err := net.SplitHostPort(addr)
	if err != nil || !hosts.Loopback(strings.ToLower(host)) {
		return nil, refused
	}
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	// "localhost" is a name: what it resolved to decides.
	if a, ok := l.Addr().(*net.TCPAddr); !ok || !a.IP.IsLoopback() {
		l.Close()
		return nil, refused
	}
	return l, nil
}

// Serve answers on l, and probes the kf agent every Interval, until Close.
func (p *Proxy) Serve(l net.Listener) error {
	go p.watch()
	if err := p.server.Serve(l); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// Close stops serving and erases the values.
func (p *Proxy) Close() {
	p.closing.Do(func() { close(p.done) })
	p.server.Close()
	p.lock()
}

// watch locks the proxy when the kf agent stops answering.
func (p *Proxy) watch() {
	t := time.NewTicker(p.interval)
	defer t.Stop()
	for {
		select {
		case <-p.done:
			return
		case <-t.C:
			if !p.unlocked() {
				p.lock()
				return
			}
		}
	}
}

// lock erases the values: every later request gets 503. Go gives no way to
// wipe the copies a request in flight already took, nor the items the vault
// client decrypted at start; those are left to the garbage collector.
func (p *Proxy) lock() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, rt := range p.routes {
		clear(rt.real)
		clear(rt.want)
	}
	p.routes = nil
	p.transport.CloseIdleConnections()
}

// statusWriter records the status of an answer for the log line.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 && (code >= 200 || code == http.StatusSwitchingProtocols) {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

// Unwrap lets the reverse proxy flush and hijack the real writer.
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (p *Proxy) ServeHTTP(rw http.ResponseWriter, r *http.Request) {
	start := time.Now()
	w := &statusWriter{ResponseWriter: rw}
	alias := "-" // a path that names no declared alias is not logged: it may hold anything
	defer func() {
		// The line holds nothing a client wrote but its method, which
		// net/http accepts as a token only.
		p.logMu.Lock()
		fmt.Fprintf(p.log, "%s %s %d %s\n", r.Method, alias, w.status, time.Since(start).Round(time.Millisecond))
		p.logMu.Unlock()
	}()

	name, rest, ok := split(r.URL)
	p.mu.RLock()
	locked := p.routes == nil
	rt := p.routes[name]
	authorized := false
	if rt != nil {
		// Exactly one value: a second one would ride along to the upstream.
		got := r.Header[rt.header]
		authorized = len(got) == 1 && subtle.ConstantTimeCompare([]byte(got[0]), rt.want) == 1
	}
	p.mu.RUnlock()
	switch {
	case locked:
		http.Error(w, LockedBody, http.StatusServiceUnavailable)
		return
	case !ok:
		http.Error(w, "the path must stay under /<alias>/", http.StatusBadRequest)
		return
	case rt == nil:
		http.Error(w, "unknown alias", http.StatusNotFound)
		return
	}
	alias = name
	if !authorized {
		http.Error(w, "the "+rt.header+" header must hold the declared value with the proxy token", http.StatusUnauthorized)
		return
	}
	if !p.unlocked() {
		p.lock()
	}
	// The value is copied only now, and only if the lock did not come first.
	p.mu.RLock()
	locked = p.routes == nil
	var value string
	if !locked {
		value = string(rt.real)
	}
	p.mu.RUnlock()
	if locked {
		http.Error(w, LockedBody, http.StatusServiceUnavailable)
		return
	}

	target := *rt.upstream
	escaped := target.EscapedPath() + rest
	target.Path, _ = url.PathUnescape(escaped) // split checked every escape
	target.RawPath = escaped
	target.RawQuery, target.ForceQuery = r.URL.RawQuery, r.URL.ForceQuery
	(&httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL = &target
			pr.Out.Host = "" // the upstream's host name, from the URL
			pr.Out.Header.Set(rt.header, value)
		},
		Transport:     p.transport,
		FlushInterval: -1, // a streamed answer goes out as it arrives
		ErrorLog:      silent,
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			// The error may quote the request: the status says enough.
			http.Error(w, "upstream unreachable", http.StatusBadGateway)
		},
	}).ServeHTTP(w, r)
}

// split returns the alias and the rest of a request path, the rest as the
// client escaped it ("" or starting with "/"). It refuses a target that names
// a host (absolute form, CONNECT, a path starting with "//") and a rest
// holding a "." or ".." segment, written plainly or escaped, with "/" or "\"
// as separator: an upstream that decodes before it cleans would leave the
// declared base path.
func split(u *url.URL) (alias, rest string, ok bool) {
	p := u.EscapedPath()
	if u.Scheme != "" || u.Host != "" || u.Opaque != "" || !strings.HasPrefix(p, "/") {
		return "", "", false
	}
	alias, rest, found := strings.Cut(p[1:], "/")
	if found {
		rest = "/" + rest
	}
	if alias == "" && found {
		return "", "", false
	}
	for _, seg := range strings.Split(rest, "/") {
		dec, err := url.PathUnescape(seg)
		if err != nil {
			return "", "", false
		}
		for _, part := range strings.FieldsFunc(dec, func(r rune) bool { return r == '/' || r == '\\' }) {
			if part == "." || part == ".." {
				return "", "", false
			}
		}
	}
	return alias, rest, true
}
