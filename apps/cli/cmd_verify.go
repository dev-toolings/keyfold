package main

import (
	"errors"
	"fmt"
	"io"
	"strconv"

	"keyfold/internal/agent"
	"keyfold/internal/client"
)

func cmdVerify(c *client.Client, args []string, stdout, stderr io.Writer) int {
	if len(args) != 0 {
		fmt.Fprintln(stderr, "usage: kf [-server URL] verify")
		return 2
	}
	v, err := c.Verify()
	if err != nil {
		if errors.Is(err, agent.ErrNoAgent) {
			fmt.Fprintln(stderr, "kf: no running agent for this vault. Run kf unlock.")
		} else {
			fmt.Fprintln(stderr, "kf: could not open the vault session. Check the server and run kf unlock.")
		}
		return 1
	}
	unreferenced := "unknown"
	if v.UnreferencedKnown() {
		unreferenced = strconv.Itoa(v.UnreferencedBlobs)
	}
	status := func(complete bool) string {
		if complete {
			return "complete"
		}
		return "incomplete"
	}
	complete := v.Complete()
	if _, err := fmt.Fprintf(stdout, "records: listed=%d readable=%d unreadable=%d inventory=%s\n"+
		"attachments: referenced=%d verified=%d missing=%d unreadable=%d wrong_size=%d digest_mismatch=%d invalid_references=%d conflicting_references=%d\n"+
		"blobs: listed=%d unreferenced=%s inventory=%s\nresult: %s\n",
		v.Records, v.ReadableRecords, v.UnreadableRecords, status(v.RecordsInventoryComplete),
		v.Referenced, v.Verified, v.Missing, v.Unreadable, v.WrongSize, v.DigestMismatch, v.InvalidReferences, v.ConflictingReferences,
		v.Blobs, unreferenced, status(v.BlobsInventoryComplete), status(complete)); err != nil {
		fmt.Fprintln(stderr, "kf: could not write the verification summary")
		return 1
	}
	if !complete {
		return exitPartial
	}
	return 0
}
