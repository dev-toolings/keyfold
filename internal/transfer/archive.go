package transfer

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"regexp"
	"slices"
	"strings"

	"keyfold/internal/vault"
)

// Portable archives are kept entirely in memory. Callers must wrap the
// manifest in age before writing any bytes to a destination.
const MaxTransfer = 128 << 20
const MaxDocument = 96 << 20

type manifest struct {
	Version int               `json:"version"`
	Items   []vault.Item      `json:"items"`
	Files   map[string][]byte `json:"files"`
}

func (m manifest) validate() error {
	if m.Version != 1 || m.Items == nil {
		return errors.New("invalid or unsupported portable manifest")
	}
	seen := map[string]bool{}
	total := 0
	for _, item := range m.Items {
		if vault.Check(item) != nil {
			return errors.New("invalid portable record")
		}
		for _, ref := range item.Attachments {
			file, ok := m.Files[ref.ID]
			id, err := hex.DecodeString(ref.ID)
			if !ok || len(id) != 16 || err != nil || ref.Name == "" || len(file) > MaxDocument || ref.Size != int64(len(file)) || fmt.Sprintf("%x", sha256.Sum256(file)) != ref.SHA256 {
				return errors.New("missing or damaged portable attachment")
			}
			if !seen[ref.ID] {
				total += len(file)
				seen[ref.ID] = true
			}
		}
	}
	if total > MaxTransfer || len(seen) != len(m.Files) {
		return errors.New("excess portable data or unreferenced attachment")
	}
	return nil
}
func Portable(items []vault.Item, files map[string][]byte) ([]byte, error) {
	m := manifest{1, items, files}
	if err := m.validate(); err != nil {
		return nil, err
	}
	return json.Marshal(m)
}
func readPortable(data []byte, report *Report) ([]vault.Item, error) {
	var m manifest
	if len(data) > 2*MaxTransfer || json.Unmarshal(data, &m) != nil {
		return nil, errors.New("invalid or oversized portable archive")
	}
	if err := m.validate(); err != nil {
		return nil, err
	}
	report.Blobs = m.Files
	for i := range m.Items {
		report.add(i)
	}
	return m.Items, nil
}
func NewRef(name string, data []byte) vault.BlobRef {
	sum := sha256.Sum256(data)
	return vault.BlobRef{ID: hex.EncodeToString(sum[:16]), Name: name, Size: int64(len(data)), SHA256: hex.EncodeToString(sum[:])}
}

// Never extract an archive into the filesystem. Check the actual decompressed
// sizes as well as advertised sizes and reject ambiguous paths.
func readArchive(data []byte) (map[string][]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(zr.File) > 10000 {
		return nil, errors.New("invalid or oversized ZIP")
	}
	files := map[string][]byte{}
	remaining := int64(MaxTransfer)
	for _, f := range zr.File {
		name := strings.TrimSuffix(f.Name, "/")
		if !fs.ValidPath(name) || name == "." || strings.ContainsAny(name, "\\\x00") || len(name) > 4096 {
			return nil, errors.New("unsafe archive path")
		}
		if f.FileInfo().IsDir() {
			continue
		}
		if _, exists := files[name]; exists || !f.Mode().IsRegular() || f.UncompressedSize64 > uint64(min(remaining, MaxDocument)) {
			return nil, errors.New("duplicate, unsupported or oversized archive entry")
		}
		r, err := f.Open()
		if err != nil {
			return nil, errors.New("unreadable archive entry")
		}
		content, err := io.ReadAll(io.LimitReader(r, min(remaining, MaxDocument)+1))
		r.Close()
		if err != nil || int64(len(content)) > min(remaining, MaxDocument) {
			return nil, errors.New("damaged or oversized archive entry")
		}
		remaining -= int64(len(content))
		files[name] = content
	}
	return files, nil
}

var invalidBW = regexp.MustCompile(`[/\\><:"|?*]`)
var repeats = regexp.MustCompile("_+")

func bwSafe(s string) string {
	return repeats.ReplaceAllString(invalidBW.ReplaceAllString(s, "_"), "_")
}

func fromBitwardenZIP(data []byte, stamp string, r *Report) ([]vault.Item, []string, error) {
	files, err := readArchive(data)
	if err != nil {
		return nil, nil, err
	}
	doc := files["data.json"]
	delete(files, "data.json")
	items, skip, err := fromBitwarden(doc, stamp, r)
	if err != nil {
		return nil, nil, err
	}
	var raw bwExport
	if err := json.Unmarshal(doc, &raw); err != nil {
		return nil, nil, errors.New("invalid ZIP manifest")
	}
	owners := map[string]int{}
	for i, b := range raw.Items {
		folder := bwSafe(b.Name)
		if _, ok := owners[folder]; ok {
			owners[folder] = -1
		} else {
			owners[folder] = i
		}
	}
	r.Blobs = map[string][]byte{}
	paths := make([]string, 0, len(files))
	for path := range files {
		paths = append(paths, path)
	}
	slices.Sort(paths)
	for _, path := range paths {
		parts := strings.Split(path, "/")
		if len(parts) != 3 || parts[0] != "attachments" {
			return nil, nil, errors.New("unexpected Bitwarden ZIP path")
		}
		index, ok := owners[parts[1]]
		if !ok || index < 0 || r.Rows[index].Item < 0 {
			return nil, nil, errors.New("orphaned or ambiguous Bitwarden attachment")
		}
		row := &r.Rows[index]
		it := &items[row.Item]
		name := parts[2]
		if len(raw.Items[index].Attachments) > 0 {
			found := ""
			for _, a := range raw.Items[index].Attachments {
				var meta struct{ FileName string }
				if json.Unmarshal(a, &meta) != nil {
					return nil, nil, errors.New("invalid attachment description")
				}
				base, ext := meta.FileName, ""
				if n := strings.LastIndexByte(base, '.'); n >= 0 {
					base, ext = base[:n], base[n:]
				}
				if bwSafe(strings.ReplaceAll(base, ".", ""))+ext == name {
					if found != "" {
						return nil, nil, errors.New("ambiguous attachment name")
					}
					found = meta.FileName
				}
			}
			if found == "" {
				return nil, nil, errors.New("unlisted Bitwarden attachment")
			}
			name = found
			row.Omitted--
		}
		ref := NewRef(name, files[path])
		it.Attachments = append(it.Attachments, ref)
		r.Blobs[ref.ID] = files[path]
	}
	for i := range r.Rows {
		row := &r.Rows[i]
		if row.Omitted != 0 {
			return nil, nil, errors.New("missing Bitwarden attachment")
		}
		if row.Status == "partial" {
			row.Reasons = slices.DeleteFunc(row.Reasons, func(s string) bool { return s == "attachments" })
			if len(row.Reasons) == 0 {
				row.Status = "complete"
			}
		}
	}
	return items, skip, nil
}
