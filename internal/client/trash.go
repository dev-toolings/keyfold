package client

import (
	"errors"
	"net/http"
	"time"

	"keyfold/internal/store"
	"keyfold/internal/vault"
)

type TrashItem struct {
	ID, Version, Name   string
	Project, Unreadable bool
	Expires             time.Time
}

func (c *Client) Trash(id vault.Identity) ([]TrashItem, error) {
	var records []store.Trashed
	if err := c.Do("GET", "/api/v1/trash", nil, &records); err != nil {
		return nil, err
	}
	items := make([]TrashItem, 0, len(records))
	for _, r := range records {
		if !store.ValidID(r.ID) || !store.ValidID(r.Version) {
			return nil, errors.New("invalid trash inventory")
		}
		item, err := vault.DecryptItem(r.Ciphertext, id)
		items = append(items, TrashItem{ID: r.ID, Version: r.Version, Name: item.Name, Project: item.Kind == vault.ProjectKind, Unreadable: err != nil, Expires: r.Expires})
	}
	return items, nil
}

func (c *Client) RestoreTrash(id vault.Identity, row TrashItem) error {
	if !store.ValidID(row.ID) || row.Unreadable {
		return errors.New("cannot restore an unreadable record")
	}
	var records []store.Entry
	if err := c.Do("GET", "/api/v1/items", nil, &records); err != nil {
		return err
	}
	for _, r := range records {
		item, err := vault.DecryptItem(r.Ciphertext, id)
		if err != nil {
			return errors.New("cannot check names while a record is unreadable")
		}
		if r.ID == row.ID || (row.Project && item.Kind == vault.ProjectKind && item.NameKey == vault.ProjectNameKey(row.Name)) || (!row.Project && item.Kind != vault.ProjectKind && item.Name == row.Name) {
			return errors.New("a record already uses that name or id")
		}
	}
	headers := http.Header{"If-Match": {row.Version}, "X-Keyfold-Inventory": {store.ItemsVersion(records)}}
	return c.DoWith("POST", "/api/v1/trash/"+row.ID+"/restore", headers, nil, nil)
}

func (c *Client) PurgeTrash(row TrashItem) error {
	if !store.ValidID(row.ID) {
		return errors.New("invalid item id")
	}
	headers := http.Header{"If-Match": {row.Version}, "X-Keyfold-Confirm": {"purge"}}
	return c.DoWith("DELETE", "/api/v1/trash/"+row.ID, headers, nil, nil)
}
