// Package releasesig signs and checks ReadyShelf releases. A release carries
// SHA256SUMS, the checksum of each of its files, and SHA256SUMS.sig, a
// signature of that list made with a key that is kept off GitHub.
package releasesig

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ed25519"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
)

const (
	SumsName      = "SHA256SUMS"
	SignatureName = "SHA256SUMS.sig"
)

// context is signed before the list, so that a signature made for something
// else is never taken for a release.
const context = "ReadyShelf release checksums\n"

// Sign returns the contents of SHA256SUMS.sig.
func Sign(key ed25519.PrivateKey, sums []byte) []byte {
	sig := ed25519.Sign(key, append([]byte(context), sums...))
	return []byte(base64.StdEncoding.EncodeToString(sig) + "\n")
}

// Verify reports whether signature was made for sums by one of the keys.
func Verify(keys []ed25519.PublicKey, sums, signature []byte) bool {
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(signature)))
	if err != nil {
		return false
	}
	message := append([]byte(context), sums...)
	for _, k := range keys {
		if len(k) == ed25519.PublicKeySize && ed25519.Verify(k, message, sig) {
			return true
		}
	}
	return false
}

// Sums reads the output of sha256sum: the checksum of each file by name.
func Sums(data []byte) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(string(data), "\n") {
		// The name is everything after the checksum, spaces and all.
		sum, name, _ := strings.Cut(strings.TrimRight(line, "\r"), " ")
		name = strings.TrimPrefix(strings.TrimPrefix(name, " "), "*")
		if b, err := hex.DecodeString(sum); err == nil && len(b) == sha256.Size && name != "" {
			out[name] = sum
		}
	}
	return out
}

// PublicKeys reads a list of keys, one to a line. # starts a comment.
func PublicKeys(text string) []ed25519.PublicKey {
	var keys []ed25519.PublicKey
	for _, line := range strings.Split(text, "\n") {
		line, _, _ = strings.Cut(line, "#")
		k, err := base64.StdEncoding.DecodeString(strings.TrimSpace(line))
		if err == nil && len(k) == ed25519.PublicKeySize {
			keys = append(keys, k)
		}
	}
	return keys
}

// keyFile is a private key, encrypted with a passphrase.
type keyFile struct {
	Public     []byte `json:"public"`
	Salt       []byte `json:"salt"`
	Iterations int    `json:"iterations"`
	Nonce      []byte `json:"nonce"`
	Sealed     []byte `json:"sealed"`
}

const (
	iterations    = 600_000
	maxIterations = 10_000_000 // a damaged file must not take hours to refuse
)

func seal(passphrase string, salt []byte, n int) (cipher.AEAD, error) {
	key, err := pbkdf2.Key(sha256.New, passphrase, salt, n, 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// NewKey makes a key pair and the file that keeps the private half.
func NewKey(passphrase string) (public ed25519.PublicKey, file []byte, err error) {
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		return nil, nil, err
	}
	k := keyFile{Public: public, Salt: []byte(rand.Text()), Iterations: iterations}
	gcm, err := seal(passphrase, k.Salt, k.Iterations)
	if err != nil {
		return nil, nil, err
	}
	k.Nonce = make([]byte, gcm.NonceSize())
	rand.Read(k.Nonce)
	k.Sealed = gcm.Seal(nil, k.Nonce, private.Seed(), public)
	file, err = json.MarshalIndent(k, "", "  ")
	return public, file, err
}

// OpenKey reads a file made by NewKey.
func OpenKey(file []byte, passphrase string) (ed25519.PrivateKey, error) {
	var k keyFile
	if err := json.Unmarshal(file, &k); err != nil || k.Iterations <= 0 || k.Iterations > maxIterations || len(k.Sealed) == 0 {
		return nil, errors.New("this is not a ReadyShelf signing key")
	}
	gcm, err := seal(passphrase, k.Salt, k.Iterations)
	if err != nil {
		return nil, err
	}
	if len(k.Nonce) != gcm.NonceSize() {
		return nil, errors.New("this signing key is damaged")
	}
	seed, err := gcm.Open(nil, k.Nonce, k.Sealed, k.Public)
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, errors.New("wrong passphrase, or the key file is damaged")
	}
	return ed25519.NewKeyFromSeed(seed), nil
}
