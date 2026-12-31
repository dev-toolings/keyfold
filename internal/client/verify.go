package client

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"

	"filippo.io/age"

	"keyfold/internal/store"
	"keyfold/internal/vault"
)

// Verification reports only counts and inventory status for a restored vault.
type Verification struct {
	Records, ReadableRecords, UnreadableRecords      int
	Blobs, UnreferencedBlobs                         int
	Referenced, Verified, Missing, Unreadable        int
	WrongSize, DigestMismatch                        int
	InvalidReferences, ConflictingReferences         int
	RecordsInventoryComplete, BlobsInventoryComplete bool
}

func (v Verification) UnreferencedKnown() bool {
	return v.RecordsInventoryComplete && v.BlobsInventoryComplete && v.UnreadableRecords == 0 && v.InvalidReferences == 0
}

func (v Verification) Complete() bool {
	return v.UnreferencedKnown() && v.Verified == v.Referenced
}

type attachmentExpectation struct {
	size               int64
	digest             [sha256.Size]byte
	valid, conflicting bool
}

// Verify reads all records and streams every referenced blob through age and
// SHA-256. Counts from health detect incomplete inventories on an idle vault.
func (c *Client) Verify() (Verification, error) {
	var result Verification
	id, err := c.loginWithAgent()
	if err != nil {
		return result, err
	}
	defer c.Logout()

	var counts struct {
		Items *int `json:"items"`
		Blobs *int `json:"blobs"`
	}
	haveCounts := c.readInventory("/api/v1/health", &counts) == nil
	var records []store.Entry
	if c.readInventory("/api/v1/items", &records) != nil {
		records = nil
	}
	result.Records = len(records)
	result.RecordsInventoryComplete = records != nil && haveCounts && counts.Items != nil && *counts.Items == len(records)
	// Include recoverable attachment references without changing active health counts.
	var trash []store.Trashed
	var response *responseError
	if err := c.readInventory("/api/v1/trash", &trash); err == nil && trash != nil {
		result.Records += len(trash)
		for _, row := range trash {
			records = append(records, row.Entry)
		}
	} else if !errors.As(err, &response) || response.statusCode != http.StatusNotFound {
		result.RecordsInventoryComplete = false
	}
	var blobs []string
	if c.readInventory("/api/v1/blobs", &blobs) != nil {
		blobs = nil
	}
	result.Blobs = len(blobs)
	result.BlobsInventoryComplete = blobs != nil && haveCounts && counts.Blobs != nil && *counts.Blobs == len(blobs)
	blobIDs := make(map[string]bool, len(blobs))
	for _, blob := range blobs {
		if !store.ValidID(blob) || blobIDs[blob] {
			result.BlobsInventoryComplete = false
			continue
		}
		blobIDs[blob] = true
	}
	refs := make(map[string]attachmentExpectation)
	seen := make(map[string]bool, len(records))
	for _, record := range records {
		if !store.ValidID(record.ID) || seen[record.ID] {
			result.RecordsInventoryComplete = false
			result.UnreadableRecords++
			continue
		}
		seen[record.ID] = true
		result.readRecord(record, id, refs)
	}
	// Process known references even if part of an inventory was unreadable.
	result.Referenced = len(refs)
	ids := make([]string, 0, len(refs))
	for blob := range refs {
		ids = append(ids, blob)
	}
	slices.Sort(ids)
	for _, blob := range ids {
		result.checkAttachment(c, id, blob, blobIDs[blob], refs[blob])
	}
	if result.UnreferencedKnown() {
		for blob := range blobIDs {
			if _, referenced := refs[blob]; !referenced {
				result.UnreferencedBlobs++
			}
		}
	}
	return result, nil
}

func (c *Client) readInventory(path string, out any) error {
	var body []byte
	if err := c.Do(http.MethodGet, path, nil, &body); err != nil {
		return err
	}
	return json.Unmarshal(body, out)
}

func (v *Verification) readRecord(record store.Entry, id vault.Identity, refs map[string]attachmentExpectation) {
	if record.ETag != store.ETag(record.Ciphertext) {
		v.UnreadableRecords++
		return
	}
	plain, err := vault.Decrypt(record.Ciphertext, id)
	if err != nil {
		v.UnreadableRecords++
		return
	}
	item, err := vault.DecodeItem(plain)
	if err != nil {
		v.UnreadableRecords++
		return
	}
	upgraded, _ := vault.Upgrade(item)
	if err := vault.Check(upgraded); err != nil {
		v.UnreadableRecords++
		return
	}
	// A missing or null size decodes to zero in BlobRef. An empty file still
	// needs an explicit size so a damaged reference cannot silently pass.
	var metadata struct {
		Attachments []struct {
			Size *int64 `json:"size"`
		} `json:"attachments"`
	}
	if err := json.Unmarshal(plain, &metadata); err != nil {
		v.UnreadableRecords++
		return
	}
	v.ReadableRecords++
	for i, ref := range item.Attachments {
		if !store.ValidID(ref.ID) {
			v.InvalidReferences++
			continue
		}
		expected := refs[ref.ID]
		digest, err := hex.DecodeString(ref.SHA256)
		switch {
		case metadata.Attachments[i].Size == nil || ref.Size < 0 || err != nil || len(digest) != sha256.Size:
			v.InvalidReferences++
		case !expected.valid:
			expected = attachmentExpectation{size: ref.Size, digest: [sha256.Size]byte(digest), valid: true}
		case ref.Size != expected.size || [sha256.Size]byte(digest) != expected.digest:
			expected.conflicting = true
		}
		refs[ref.ID] = expected
	}
}

func (v *Verification) checkAttachment(c *Client, id vault.Identity, blob string, listed bool, expected attachmentExpectation) {
	if expected.conflicting {
		v.ConflictingReferences++
	}
	hash := sha256.New()
	var size int64
	err := c.Do(http.MethodGet, "/api/v1/blobs/"+blob, nil, func(body io.Reader) error {
		plain, err := age.Decrypt(body, id)
		if err != nil {
			return err
		}
		size, err = io.Copy(hash, plain)
		return err
	})
	if err != nil {
		var response *responseError
		if errors.As(err, &response) && response.statusCode == http.StatusNotFound {
			v.Missing++
			if listed {
				v.BlobsInventoryComplete = false
			}
		} else {
			v.Unreadable++
		}
		return
	}
	if !listed {
		v.BlobsInventoryComplete = false
	}
	if !expected.valid || expected.conflicting {
		return
	}
	sizeOK, digestOK := size == expected.size, bytes.Equal(hash.Sum(nil), expected.digest[:])
	if !sizeOK {
		v.WrongSize++
	}
	if !digestOK {
		v.DigestMismatch++
	}
	if sizeOK && digestOK {
		v.Verified++
	}
}
