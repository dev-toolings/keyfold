package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"

	"filippo.io/age"
	"keyfold/internal/client"
	"keyfold/internal/store"
	"keyfold/internal/transfer"
	"keyfold/internal/vault"
)

func readTransferFile(c *client.Client, id vault.Identity, ref vault.BlobRef) ([]byte, error) {
	if !store.ValidID(ref.ID) || ref.Size < 0 || ref.Size > transfer.MaxDocument {
		return nil, errors.New("invalid or oversized attachment")
	}
	var data []byte
	err := c.Do("GET", "/api/v1/blobs/"+ref.ID, nil, func(r io.Reader) error {
		plain, err := age.Decrypt(r, id)
		if err != nil {
			return err
		}
		data, err = io.ReadAll(io.LimitReader(plain, ref.Size+1))
		return err
	})
	if err != nil || int64(len(data)) != ref.Size || fmt.Sprintf("%x", sha256.Sum256(data)) != ref.SHA256 {
		return nil, errors.New("attachment missing, damaged or unreadable")
	}
	return data, nil
}

func exportPortable(c *client.Client, id vault.Identity, items []vault.Item) ([]byte, error) {
	files := map[string][]byte{}
	remaining := int64(transfer.MaxTransfer)
	for _, it := range items {
		for _, ref := range it.Attachments {
			if _, ok := files[ref.ID]; ok {
				continue
			}
			if ref.Size > remaining {
				return nil, errors.New("portable archive exceeds 128 MiB of attachments")
			}
			data, err := readTransferFile(c, id, ref)
			if err != nil {
				return nil, err
			}
			remaining -= ref.Size
			files[ref.ID] = data
		}
	}
	return transfer.Portable(items, files)
}

// Never trust source identifiers as destination paths. A vault-specific ID
// lets a retry find files uploaded before a failed item write.
func destinationFiles(id vault.Identity, items []vault.Item, files map[string][]byte) map[string][]byte {
	destination := map[string][]byte{}
	for _, it := range items {
		for i, ref := range it.Attachments {
			mac := hmac.New(sha256.New, []byte(id.String()))
			mac.Write([]byte("keyfold-import-file-v1\x00" + ref.SHA256))
			key := fmt.Sprintf("%x", mac.Sum(nil)[:16])
			it.Attachments[i].ID = key
			destination[key] = files[ref.ID]
		}
	}
	return destination
}

func uploadTransferFiles(c *client.Client, id vault.Identity, files map[string][]byte) error {
	if len(files) == 0 {
		return nil
	}
	var ids []string
	if err := c.Do("GET", "/api/v1/blobs", nil, &ids); err != nil {
		return err
	}
	existing := map[string]bool{}
	for _, key := range ids {
		existing[key] = true
	}
	for key, data := range files {
		if !existing[key] {
			encrypted, err := vault.Encrypt(data, id.Recipient())
			if err != nil {
				return err
			}
			if err := c.Do("PUT", "/api/v1/blobs/"+key, encrypted, nil); err != nil {
				return err
			}
		}
		ref := transfer.NewRef("", data)
		ref.ID = key
		got, err := readTransferFile(c, id, ref)
		if err != nil || !bytes.Equal(got, data) {
			return errors.New("attachment verification failed")
		}
	}
	return nil
}
