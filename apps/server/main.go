// Command keyfold-server serves the vault API and, optionally, the built web UI.
package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/mail"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"filippo.io/age"
	"golang.org/x/term"

	"keyfold/internal/api"
	"keyfold/internal/logger"
	"keyfold/internal/smtpmail"
	"keyfold/internal/store"
	"keyfold/internal/tenants"
	"keyfold/internal/version"
)

// shutdownGrace is how long requests in flight get to finish after a stop signal.
const shutdownGrace = 15 * time.Second

func main() {
	listen := flag.String("listen", "127.0.0.1:8717", "listen address")
	data := flag.String("data", "./data", "vault data directory")
	web := flag.String("web", "", "directory of the built web UI to serve (optional)")
	maxBlob := flag.Int64("max-blob", api.DefaultMaxBlob, "largest attachment accepted, in bytes")
	allowedHosts := flag.String("allowed-hosts", os.Getenv("KEYFOLD_ALLOWED_HOSTS"),
		"comma separated host names accepted besides loopback ones: the names a TLS reverse proxy answers to (default $KEYFOLD_ALLOWED_HOSTS)")
	extensionOrigin := flag.String("extension-origin", os.Getenv("KEYFOLD_EXTENSION_ORIGIN"), "exact trusted browser extension origin for bearer sessions")
	factorFile := flag.String("factor-key-file", os.Getenv("KEYFOLD_FACTOR_KEY_FILE"), "private 32-byte login factor protection key file")
	previousFile := flag.String("previous-factor-key-file", "", "previous login factor key file during rotation only")
	disableTOTP := flag.Bool("disable-totp", false, "turn the second factor off and exit (recovery, needs disk access)")
	backup := flag.String("backup", "", "write the whole data directory to this new archive `file`, or to standard output with -, and exit (a server may be running)")
	recipient := flag.String("backup-recipient-file", "", "encrypt -backup to the age public recipient in this file")
	restore := flag.String("restore", "", "recreate the data directory from a -backup archive `file` and exit (the directory must be missing or empty)")
	identity := flag.String("restore-identity-file", "", "decrypt -restore with the age identity in this file")
	showVersion := flag.Bool("version", false, "print the version and exit")
	probe := flag.Bool("probe", false, "ask the server on the -listen address whether it is alive, then exit 0 if it is and 1 if not")
	family := flag.Bool("family", false, "enable shared collections across explicitly attached accounts")
	var tenantSpecs []string
	flag.Func("tenant", "additional vault host=absolute-directory (repeatable)", func(spec string) error { tenantSpecs = append(tenantSpecs, spec); return nil })
	flag.Parse()
	if *showVersion {
		fmt.Println("keyfold-server", version.Display())
		return
	}
	if *probe {
		if err := probeAlive(*listen); err != nil {
			fmt.Fprintln(os.Stderr, "keyfold-server:", err)
			os.Exit(1)
		}
		return
	}
	logs := os.Stdout
	if *backup == "-" {
		logs = os.Stderr // standard output carries the archive
	}
	slog.SetDefault(logger.New(os.Getenv("KEYFOLD_ENV"), logs))

	if (*recipient != "" && *backup == "") || (*identity != "" && *restore == "") || (*backup != "" && *restore != "") {
		slog.Error("use -backup-recipient-file with -backup or -restore-identity-file with -restore")
		os.Exit(2)
	}
	if *backup != "" {
		if err := backupTo(*data, *backup, *recipient); err != nil {
			slog.Error("backup", "err", err)
			os.Exit(1)
		}
		slog.Info("backup written", "data", *data, "file", *backup)
		return
	}
	if *restore != "" {
		if err := restoreFrom(*data, *restore, *identity); err != nil {
			slog.Error("restore", "err", err)
			os.Exit(1)
		}
		slog.Info("vault restored", "data", *data, "file", *restore)
		return
	}

	st, err := store.Open(*data)
	if err != nil {
		slog.Error("open data dir", "err", err)
		os.Exit(1)
	}
	if *disableTOTP {
		if err := st.ClearTOTP(); err != nil {
			slog.Error("disable TOTP", "err", err)
			os.Exit(1)
		}
		slog.Info("TOTP disabled", "data", *data)
		return
	}
	if err := st.Lock(); err != nil {
		slog.Error("lock data dir", "err", err, "data", *data)
		os.Exit(1)
	}
	if *extensionOrigin != "" && !api.ValidExtensionOrigin(*extensionOrigin) {
		slog.Error("invalid extension origin")
		os.Exit(2)
	}
	opts := api.Options{ExtensionOrigin: *extensionOrigin, MaxBlob: *maxBlob, Hosts: hostList(*allowedHosts)}
	if *family {
		opts.Family = api.NewFamily(st)
	}
	if err := emailSetup(&opts); err != nil {
		slog.Error("email setup", "err", err)
		os.Exit(1)
	}
	if *web != "" {
		if info, err := os.Stat(*web); err == nil && info.IsDir() {
			opts.Web = spa(*web)
		} else {
			slog.Warn("web dir not found, serving the API only", "dir", *web)
		}
	}
	roots := []string{*data, *web}
	for _, spec := range tenantSpecs {
		_, dir, _ := strings.Cut(spec, "=")
		roots = append(roots, dir)
	}
	key, err := readFactorKey(*factorFile, roots)
	if err != nil {
		slog.Error("factor key", "err", err)
		os.Exit(1)
	}
	previous, err := readFactorKey(*previousFile, roots)
	if err != nil {
		slog.Error("previous factor key", "err", err)
		os.Exit(1)
	}
	handler, err := tenants.New(st, *data, opts, tenantSpecs, key, previous)
	clear(key)
	clear(previous)
	if err != nil {
		slog.Error("configure accounts", "err", err)
		os.Exit(1)
	}
	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		slog.Error("listen", "err", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	slog.Info("keyfold-server listening", "url", "http://"+*listen, "data", *data, "allowedHosts", opts.Hosts)
	if err := serve(ctx, handler, ln); err != nil {
		slog.Error("server stopped", "err", err)
		os.Exit(1)
	}
	slog.Info("keyfold-server stopped")
}

// serve answers requests on ln until ctx ends, then stops accepting and lets
// the requests in flight finish for up to shutdownGrace. It bounds how long a
// client may take to send its headers or hold an idle connection, but not a
// body: an attachment upload can be long.
func serve(ctx context.Context, h http.Handler, ln net.Listener) error {
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	failed := make(chan error, 1)
	go func() { failed <- srv.Serve(ln) }()
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	grace, cancel := context.WithTimeout(context.Background(), shutdownGrace)
	defer cancel()
	if err := srv.Shutdown(grace); err != nil {
		return err
	}
	if err := <-failed; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// probeAlive asks the server listening on addr for the loopback alive probe.
// The container image has no shell and no HTTP client, so its health check
// runs this binary. A listen address on every interface is reached through
// loopback, the only client the probe answers 200 to.
func probeAlive(addr string) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
		host = "127.0.0.1"
	}
	client := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{}}
	resp, err := client.Get("http://" + net.JoinHostPort(host, port) + api.AlivePath)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("alive probe answered HTTP %d", resp.StatusCode)
	}
	return nil
}

// emailSetup reads KEYFOLD_OWNER_EMAIL and the KEYFOLD_SMTP_* variables. With
// no owner email, setup keeps the install token.
func emailSetup(o *api.Options) error {
	owner := os.Getenv("KEYFOLD_OWNER_EMAIL")
	if owner == "" {
		return nil
	}
	addr, err := mail.ParseAddress(owner)
	if err != nil {
		return fmt.Errorf("KEYFOLD_OWNER_EMAIL: %w", err)
	}
	m := smtpmail.SMTP{
		Addr:     os.Getenv("KEYFOLD_SMTP_ADDR"),
		Username: os.Getenv("KEYFOLD_SMTP_USER"),
		Password: os.Getenv("KEYFOLD_SMTP_PASSWORD"),
	}
	m.From = cmp.Or(os.Getenv("KEYFOLD_SMTP_FROM"), m.Username)
	if _, _, err := net.SplitHostPort(m.Addr); err != nil {
		return fmt.Errorf("KEYFOLD_SMTP_ADDR must be host:port, such as smtp.gmail.com:587: %w", err)
	}
	if m.From == "" {
		return errors.New("set KEYFOLD_SMTP_FROM or KEYFOLD_SMTP_USER")
	}
	o.OwnerEmail, o.Mailer = addr.Address, m
	return nil
}

// hostList splits the -allowed-hosts value into lower case host names.
func hostList(v string) []string {
	return strings.FieldsFunc(strings.ToLower(v), func(r rune) bool { return r == ',' || r == ' ' })
}

// backupTo archives the data directory into a new 0600 file. The archive is
// written under a ".partial" name and renamed once whole and flushed: a backup
// that fails, or is killed, leaves no file to be taken for a good one, and can
// be run again. It refuses a name already taken, before the work and again
// before the rename: a guard against a slip of the operator, not against a
// file made on purpose in between. A rename, unlike a hard link, works on
// every file system a backup may go to.
//
// The name "-" sends the archive to standard output instead, for a caller that
// cannot reach the server's file system, such as docker exec on an image with
// no shell. The caller then owns the file: a failed backup leaves it cut short.
func backupTo(dir, file, recipientFile string) error {
	if file == "-" {
		if term.IsTerminal(int(os.Stdout.Fd())) {
			return errors.New("standard output is a terminal: redirect the archive to a file")
		}
		return writeArchive(dir, os.Stdout, recipientFile)
	}
	taken := func() error {
		if _, err := os.Lstat(file); err == nil {
			return fmt.Errorf("%s exists: a backup never writes over a file", file)
		}
		return nil
	}
	if err := taken(); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(file), filepath.Base(file)+".partial-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // no-op after the rename
	if err := writeArchive(dir, f, recipientFile); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := taken(); err != nil {
		return err
	}
	if err := os.Rename(f.Name(), file); err != nil {
		return err
	}
	d, err := os.Open(filepath.Dir(file))
	if err == nil {
		err = d.Sync()
		d.Close()
	}
	if err != nil {
		return fmt.Errorf("%s is written, but its directory could not be flushed to disk: %w", file, err)
	}
	return nil
}

// Encrypt the whole archive, including the second factor, before writing any
// bytes to disk. A bad recipient must never fall back to an unencrypted tar.
func writeArchive(dir string, f *os.File, recipientFile string) error {
	if recipientFile == "" {
		return store.Backup(dir, f)
	}
	pub, err := os.Open(recipientFile)
	if err != nil {
		return err
	}
	defer pub.Close()
	recipients, err := age.ParseRecipients(pub)
	if err != nil || len(recipients) != 1 {
		return errors.New("expected a single age backup recipient")
	}
	w, err := age.Encrypt(f, recipients[0])
	if err != nil {
		return err
	}
	if err := store.Backup(dir, w); err != nil {
		return err
	}
	return w.Close()
}

func restoreFrom(dir, file, identityFile string) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	if identityFile == "" {
		return store.Restore(dir, f)
	}
	private, err := os.Open(identityFile)
	if err != nil {
		return err
	}
	defer private.Close()
	ids, err := age.ParseIdentities(private)
	if err != nil {
		return errors.New("could not read the backup identity")
	}
	r, err := age.Decrypt(f, ids...)
	if err != nil {
		return errors.New("cannot decrypt the archive with this backup identity")
	}
	return store.Restore(dir, r)
}

// spa serves the built UI and answers index.html for paths that are not
// files, so client-side routes such as /vault survive a page reload.
func spa(dir string) http.Handler {
	files := http.FileServer(http.Dir(dir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := os.Stat(filepath.Join(dir, filepath.Clean("/"+r.URL.Path))); err != nil {
			http.ServeFile(w, r, filepath.Join(dir, "index.html"))
			return
		}
		files.ServeHTTP(w, r)
	})
}
