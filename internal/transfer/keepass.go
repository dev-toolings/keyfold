package transfer

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"keyfold/internal/vault"
	"strings"
)

type kpGroup struct {
	Name    string
	Groups  []kpGroup `xml:"Group"`
	Entries []struct {
		Strings []struct {
			Key   string
			Value struct {
				Protected string `xml:"Protected,attr"`
				Memory    string `xml:"ProtectInMemory,attr"`
				Text      string `xml:",chardata"`
			}
		} `xml:"String"`
		History []struct{} `xml:"History>Entry"`
		Files   []struct{} `xml:"Binary"`
	} `xml:"Entry"`
}

func fromKeePass(data []byte, stamp string, report *Report) ([]vault.Item, error) {
	if bytes.HasPrefix(data, []byte{3, 217, 162, 154}) {
		return nil, errors.New("encrypted KeePass database: select a KeePass 2 XML export")
	}
	invalid := errors.New("invalid or oversized KeePass 2 XML export")
	if len(data) > 32<<20 {
		return nil, invalid
	}
	dec := xml.NewDecoder(bytes.NewReader(data))
	depth, roots := 0, 0
	for n := 0; ; n++ {
		t, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil || n > 1_000_000 {
			return nil, invalid
		}
		switch t.(type) {
		case xml.StartElement:
			if depth == 0 {
				roots++
			}
			depth++
			if depth > 64 {
				return nil, invalid
			}
		case xml.EndElement:
			depth--
		case xml.Directive:
			return nil, invalid
		case xml.CharData:
			if depth == 0 && len(bytes.TrimSpace(t.(xml.CharData))) > 0 {
				return nil, invalid
			}
		}
	}
	var doc struct {
		XMLName xml.Name  `xml:"KeePassFile"`
		Groups  []kpGroup `xml:"Root>Group"`
	}
	if roots != 1 || xml.Unmarshal(data, &doc) != nil || len(doc.Groups) == 0 {
		return nil, invalid
	}
	var items []vault.Item
	var visit func(kpGroup, string) error
	visit = func(g kpGroup, folder string) error {
		if folder != "" {
			folder += "/"
		}
		folder += g.Name
		if len(folder) > 4096 {
			return invalid
		}
		for _, entry := range g.Entries {
			row := report.add(len(items))
			it := newItem(fmt.Sprintf("import-%d", len(items)+1), "login", stamp)
			it.Folder = folder
			if len(entry.History) > 0 {
				row.loss("history")
			}
			if len(entry.Files) > 0 {
				row.loss("attachments")
				row.Omitted = len(entry.Files)
			}
			seen := map[string]bool{}
			for _, pair := range entry.Strings {
				if strings.EqualFold(pair.Value.Protected, "true") {
					return errors.New("protected KeePass field: select a decrypted XML export")
				}
				s := pair.Value.Text
				if s == "" {
					continue
				}
				key := pair.Key
				if seen[key] {
					row.loss("duplicate-field")
					it.Fields = append(it.Fields, vault.Field{Name: key, Value: s, Hidden: true})
					continue
				}
				seen[key] = true
				switch key {
				case "Title":
					it.Name = s
				case "Password":
					it.Value = s
				case "UserName":
					it.Username = s
				case "URL":
					it.URLs = []string{s}
				case "Notes":
					it.Note = s
				case "otp":
					it.TOTP = s
				default:
					it.Fields = append(it.Fields, vault.Field{Name: key, Value: s, Hidden: strings.EqualFold(pair.Value.Memory, "true")})
				}
			}
			if it.Value == "" && it.Username == "" && len(it.URLs) == 0 && it.Note != "" {
				it.Kind = "note"
				it.Value, it.Note = it.Note, ""
			}
			items = append(items, it)
		}
		for _, sub := range g.Groups {
			if err := visit(sub, folder); err != nil {
				return err
			}
		}
		return nil
	}
	for _, g := range doc.Groups {
		if err := visit(g, ""); err != nil {
			return nil, err
		}
	}
	return items, nil
}
