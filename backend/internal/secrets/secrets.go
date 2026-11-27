// Package secrets encrypts settings such as SMTP passwords and OIDC client secrets at rest
// with AES-256-GCM. The key lives in DATA_DIR/secret.key (64 hex characters, created on
// first start with mode 0600).
//
// Stored format: Prefix + base64(nonce || ciphertext || tag). Every value gets a fresh
// random 96-bit nonce, and the setting name is authenticated as associated data, so a
// ciphertext cannot be copied to another setting.
package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Prefix marks encrypted values in the settings table.
const Prefix = "enc:v1:"

// KeySize is the AES-256 key length in bytes.
const KeySize = 32

// ErrDecrypt is returned for any value that cannot be decrypted (wrong key, tampered,
// truncated or malformed); the cause is deliberately not distinguished.
var ErrDecrypt = errors.New("cannot decrypt value (wrong secret.key or corrupted data)")

// LoadOrCreateKey reads the 32-byte key (hex) from path or creates it with mode 0600.
// An existing key file that is readable by group or others is tightened to 0600.
func LoadOrCreateKey(path string) ([]byte, error) {
	if b, err := os.ReadFile(path); err == nil {
		key, err := hex.DecodeString(strings.TrimSpace(string(b)))
		if err != nil || len(key) != KeySize {
			return nil, errors.New("secret.key is corrupt (expected 64 hex characters)")
		}
		if st, err := os.Stat(path); err == nil && st.Mode().Perm()&0o077 != 0 {
			_ = os.Chmod(path, 0o600) // best effort; the key is still usable
		}
		return key, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	key := make([]byte, KeySize)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	// Write to a temporary file first and publish it with a hard link, which fails if the
	// key already exists: concurrent starters never observe a partially written key file.
	tmp, err := os.CreateTemp(filepath.Dir(path), ".secret.key.*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return nil, err
	}
	if _, err := tmp.WriteString(hex.EncodeToString(key) + "\n"); err != nil {
		tmp.Close()
		return nil, err
	}
	if err := tmp.Close(); err != nil {
		return nil, err
	}
	if err := os.Link(tmp.Name(), path); err != nil {
		if errors.Is(err, os.ErrExist) { // created concurrently: use that key
			return LoadOrCreateKey(path)
		}
		return nil, err
	}
	return key, nil
}

// Encrypt seals plain with AES-256-GCM. The setting name is authenticated data, so a
// ciphertext cannot be moved to another setting.
func Encrypt(key []byte, name, plain string) (string, error) {
	gcm, err := newGCM(key)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	out := gcm.Seal(nonce, nonce, []byte(plain), []byte(name))
	return Prefix + base64.StdEncoding.EncodeToString(out), nil
}

// Decrypt opens a value produced by Encrypt for the same name. Values without the
// Prefix are rejected (they are not secrets); every other failure is ErrDecrypt.
func Decrypt(key []byte, name, stored string) (string, error) {
	if !strings.HasPrefix(stored, Prefix) {
		return "", errors.New("not an encrypted value")
	}
	gcm, err := newGCM(key)
	if err != nil {
		return "", err
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(stored, Prefix))
	if err != nil || len(raw) < gcm.NonceSize()+gcm.Overhead() {
		return "", ErrDecrypt
	}
	plain, err := gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], []byte(name))
	if err != nil {
		return "", ErrDecrypt
	}
	return string(plain), nil
}

// IsEncrypted reports whether a stored value carries the encryption prefix.
func IsEncrypted(stored string) bool { return strings.HasPrefix(stored, Prefix) }

func newGCM(key []byte) (cipher.AEAD, error) {
	if len(key) != KeySize {
		return nil, fmt.Errorf("secret key must be %d bytes, got %d", KeySize, len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}
