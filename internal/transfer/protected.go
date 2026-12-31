package transfer

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"golang.org/x/crypto/argon2"
	"strings"
)

// OpenBitwarden opens a password-protected individual JSON export. Account-bound
// exports require the original Bitwarden account. Never guess a missing KDF.
func OpenBitwarden(data []byte, prompt func() (string, error)) ([]byte, error) {
	var header struct {
		Encrypted, PasswordProtected             bool
		Salt, Data                               string
		Validation                               string `json:"encKeyValidation_DO_NOT_EDIT"`
		KDFType                                  *int
		KDFIterations, KDFMemory, KDFParallelism int
	}
	if json.Unmarshal(data, &header) != nil {
		return nil, errors.New("invalid Bitwarden JSON")
	}
	if !header.Encrypted {
		return data, nil
	}
	if !header.PasswordProtected {
		return nil, errors.New("account-bound Bitwarden export: use Bitwarden to create a password-protected personal export")
	}
	unsupported := errors.New("unsupported Bitwarden password export or KDF settings")
	salt, err := base64.StdEncoding.DecodeString(header.Salt)
	if err != nil || len(salt) != 16 || header.KDFType == nil || header.Validation == "" || header.Data == "" {
		return nil, unsupported
	}
	iterations, memory, parallel := header.KDFIterations, header.KDFMemory, header.KDFParallelism
	// Resource bounds apply before prompting or allocating attacker-controlled memory.
	switch *header.KDFType {
	case 0:
		if iterations < 5000 || iterations > 2_000_000 {
			return nil, unsupported
		}
	case 1:
		if iterations < 2 || iterations > 10 || memory < 16 || memory > 256 || parallel < 1 || parallel > 16 {
			return nil, unsupported
		}
	default:
		return nil, unsupported
	}
	password, err := prompt()
	if err != nil {
		return nil, err
	}
	var raw []byte
	if *header.KDFType == 0 {
		raw, err = pbkdf2.Key(sha256.New, password, []byte(header.Salt), iterations, 32)
		if err != nil {
			return nil, unsupported
		}
	} else {
		digest := sha256.Sum256([]byte(header.Salt))
		raw = argon2.IDKey([]byte(password), digest[:], uint32(iterations), uint32(memory)*1024, uint8(parallel), 32)
	}
	defer clear(raw)
	enc, err := hkdf.Expand(sha256.New, raw, "enc", 32)
	if err != nil {
		return nil, err
	}
	defer clear(enc)
	mac, err := hkdf.Expand(sha256.New, raw, "mac", 32)
	if err != nil {
		return nil, err
	}
	defer clear(mac)
	if _, err := openEncString(header.Validation, enc, mac); err != nil {
		return nil, err
	}
	return openEncString(header.Data, enc, mac)
}

// Bitwarden EncString type 2 authenticates the IV and ciphertext together.
// Only authenticated input may be passed to the CBC decoder.
func openEncString(s string, enc, mac []byte) ([]byte, error) {
	invalid := errors.New("wrong passphrase or damaged Bitwarden export")
	raw, ok := strings.CutPrefix(s, "2.")
	parts := strings.SplitN(raw, "|", 4)
	if !ok || len(parts) != 3 {
		return nil, invalid
	}
	var values [3][]byte
	for i, p := range parts {
		data, err := base64.StdEncoding.DecodeString(p)
		if err != nil {
			return nil, invalid
		}
		values[i] = data
	}
	iv, ct, tag := values[0], values[1], values[2]
	if len(iv) != aes.BlockSize || len(ct) == 0 || len(ct)%aes.BlockSize != 0 {
		return nil, invalid
	}
	h := hmac.New(sha256.New, mac)
	h.Write(iv)
	h.Write(ct)
	if !hmac.Equal(tag, h.Sum(nil)) {
		return nil, invalid
	}
	block, err := aes.NewCipher(enc)
	if err != nil {
		return nil, invalid
	}
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(ct, ct)
	n := int(ct[len(ct)-1])
	if n < 1 || n > aes.BlockSize || !bytes.Equal(ct[len(ct)-n:], bytes.Repeat([]byte{byte(n)}, n)) {
		return nil, invalid
	}
	return ct[:len(ct)-n], nil
}
