package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"keyfold/internal/agent"
	"keyfold/internal/client"
	"keyfold/internal/proxy"
)

// cmdProxy forwards requests to the upstreams of proxy.json with the vault
// credential added. With a command, it returns that command's exit code.
func cmdProxy(c *client.Client, args []string, stdin *os.File, stdout, stderr io.Writer) (int, error) {
	fs := flag.NewFlagSet("proxy", flag.ContinueOnError)
	fs.SetOutput(stderr)
	listen := fs.String("listen", "127.0.0.1:0", "loopback address to listen on")
	if err := fs.Parse(args); err != nil {
		return 0, err
	}
	path, err := proxy.Path()
	if err != nil {
		return 0, err
	}
	entries, err := proxy.Load(path)
	if err != nil {
		return 0, err
	}
	_, items, err := c.Open()
	if err != nil {
		return 0, err
	}
	now := time.Now()
	// With a command, that command owns the terminal: a request line would
	// land in the middle of what it displays. The log is for kf proxy alone.
	requestLog := stderr
	if fs.NArg() > 0 {
		requestLog = io.Discard
	}
	p, err := proxy.New(entries, func(ref string) (string, error) { return client.Resolve(items, ref, now) }, proxy.Options{
		// Only whether the agent answers matters: the identity it answers
		// with is dropped at once.
		Unlocked: func() bool { _, err := agent.Identity(c.Base); return err == nil },
		Log:      requestLog,
	})
	c.Logout() // the session is not needed while the proxy serves
	if err != nil {
		return 0, err
	}
	defer p.Close()
	l, err := proxy.Listen(*listen)
	if err != nil {
		return 0, err
	}
	// What a client needs: the address of each alias and the throwaway
	// token. No vault value.
	vars := make([]string, 0, len(entries)+1)
	for _, e := range entries {
		vars = append(vars, "KF_PROXY_"+strings.ToUpper(strings.ReplaceAll(e.Alias, "-", "_"))+"=http://"+l.Addr().String()+"/"+e.Alias)
	}
	vars = append(vars, "KF_PROXY_TOKEN="+p.Token())
	served := make(chan error, 1)
	go func() { served <- p.Serve(l) }()

	if fs.NArg() == 0 {
		stop := make(chan os.Signal, 1)
		signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
		defer signal.Stop(stop)
		for _, v := range vars {
			fmt.Fprintln(stdout, v)
		}
		select {
		case <-stop:
			return 0, nil
		case err := <-served:
			return 0, err
		}
	}

	cmd := exec.Command(fs.Arg(0), fs.Args()[1:]...)
	cmd.Env, cmd.Stdin, cmd.Stdout, cmd.Stderr = append(os.Environ(), vars...), stdin, stdout, stderr
	err = cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode(), nil
	}
	return 0, err
}
