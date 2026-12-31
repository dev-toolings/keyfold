package transfer

import (
	"keyfold/internal/vault"
	"slices"
	"strconv"
	"strings"
)

type Report struct {
	Rows  []Row
	Blobs map[string][]byte `json:"-"`
}
type Row struct {
	Item    int
	Status  string
	Reasons []string
	Omitted int
}

func (r *Report) add(i int) *Row {
	r.Rows = append(r.Rows, Row{Item: i, Status: "complete"})
	return &r.Rows[len(r.Rows)-1]
}
func (r *Row) fail(reason string) { r.Status = "failed"; r.Reasons = []string{reason}; r.Item = -1 }
func (r *Row) skip(reason string) { r.Status = "skipped"; r.Reasons = []string{reason}; r.Item = -1 }
func (r *Row) loss(reason string) {
	r.Status = "partial"
	if !slices.Contains(r.Reasons, reason) {
		r.Reasons = append(r.Reasons, reason)
	}
}

const matchField = "keyfold:uri-match:"

var cardKeys = map[string]bool{"number": true, "brand": true, "cardholderName": true, "code": true, "expYear": true, "expMonth": true}
var identityKeys = strings.Fields("title firstName middleName lastName address1 address2 address3 city state postalCode country company email phone ssn username passportNumber licenseNumber")

func sensitive(k string) bool {
	return slices.Contains([]string{"number", "code", "ssn", "passportNumber", "licenseNumber"}, k)
}
func putStructured(b *bwItem, f vault.Field) bool {
	if b.Login != nil && strings.HasPrefix(f.Name, matchField) && !f.Hidden {
		i, e := strconv.Atoi(strings.TrimPrefix(f.Name, matchField))
		n, err := strconv.Atoi(f.Value)
		if e == nil && err == nil && i >= 0 && i < len(b.Login.URIs) && b.Login.URIs[i].Match == nil {
			b.Login.URIs[i].Match = &n
			return true
		}
	}
	var dst map[string]any
	if b.Card != nil && cardKeys[f.Name] {
		dst = b.Card
	}
	if b.Identity != nil && slices.Contains(identityKeys, f.Name) {
		dst = b.Identity
	}
	if dst == nil || dst[f.Name] != nil || f.Hidden && !sensitive(f.Name) {
		return false
	}
	dst[f.Name] = f.Value
	return true
}
