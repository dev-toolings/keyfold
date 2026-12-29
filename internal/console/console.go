// Package console provides a terminal view over the owner's admin connection.
package console

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"keyfold/internal/access"
)

// Run refreshes only on operator input. The caller supplies owner-only callbacks.
func Run(in io.Reader, out io.Writer, report func() (access.Report, error), decide func(string, bool) error, revoke func() error) error {
	input := bufio.NewScanner(in)
	var message string
	for {
		r, err := report()
		if err != nil {
			return errors.New("cannot read owner session report")
		}
		var view strings.Builder
		render(&view, r)
		if message != "" {
			fmt.Fprintln(&view, message)
		}
		fmt.Fprint(&view, "approve ID | deny ID | revoke | refresh | quit\n> ")
		if _, err := io.WriteString(out, view.String()); err != nil {
			return errors.New("cannot display session report")
		}
		if !input.Scan() {
			if input.Err() != nil {
				return errors.New("cannot read console command")
			}
			return nil
		}
		fields := strings.Fields(input.Text())
		message = "invalid command"
		if len(fields) == 1 {
			switch fields[0] {
			case "quit":
				return nil
			case "refresh":
				message = ""
			case "revoke":
				message = "session revoked"
				if revoke() != nil {
					message = "revocation failed"
				}
			}
		} else if len(fields) == 2 && (fields[0] == "approve" || fields[0] == "deny") {
			message = "unknown request ID"
			for _, p := range r.Pending {
				if p.ID == fields[1] {
					message = "decision recorded"
					if decide(p.ID, fields[0] == "approve") != nil {
						message = "decision failed (refresh to check request status)"
					}
					break
				}
			}
		}
	}
}

func render(w io.Writer, r access.Report) {
	s := r.Session
	ttl := max(0, time.Until(s.Expires).Round(time.Second))
	fmt.Fprintf(w, "Session %+q  profile=%+q  revoked=%t\nexpires=%s (%s left)  remaining=%d  budget=%d\n", s.ID, s.Profile, s.Revoked, s.Expires.UTC().Format(time.RFC3339), ttl, s.Remaining, s.Budget)
	section := func(label string, n int) {
		if n == 0 {
			fmt.Fprintln(w, label, "(none)")
		} else {
			fmt.Fprintln(w, label)
		}
	}
	operation := func(op access.Operation) {
		fmt.Fprintf(w, "  %+q  service=%+q kind=%+q cost=%d approval=%t", op.Name, op.Service, op.Kind, op.Cost, op.Approval)
		if op.Method != "" || op.Path != "" {
			fmt.Fprintf(w, "  %+q %+q", op.Method, op.Path)
		}
		if op.Tool != "" {
			fmt.Fprintf(w, "  tool=%+q", op.Tool)
		}
		fmt.Fprintln(w)
	}
	section("Permissions", len(s.Operations))
	for _, op := range s.Operations {
		operation(op)
	}
	section("Pending requests", len(r.Pending))
	for _, p := range r.Pending {
		fmt.Fprintf(w, "  ID=%+q", p.ID)
		if p.Destination != "" {
			fmt.Fprintf(w, "  destination=%+q", p.Destination)
		}
		operation(p.Operation)
	}
	section("Activity", len(r.Events))
	for _, e := range r.Events {
		fmt.Fprintf(w, "  %s  %+q  %+q\n", e.Time.UTC().Format(time.RFC3339), e.Name, e.Status)
	}
}
