// Package tokenutil generates random secrets and hashes them for storage. Sessions, API
// tokens and webhook secrets are stored only as SHA-256 hashes.
package tokenutil

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
)

// Hash returns the hex-encoded SHA-256 of t.
func Hash(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

// RandomHex returns n random bytes, hex-encoded (2n characters).
// It panics only when the system's random source fails, which is unrecoverable.
func RandomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic("tokenutil: crypto/rand failed: " + err.Error())
	}
	return hex.EncodeToString(b)
}
