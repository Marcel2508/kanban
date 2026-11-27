package secrets

import (
	"bytes"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func testKey(t *testing.T, b byte) []byte {
	t.Helper()
	return bytes.Repeat([]byte{b}, KeySize)
}

func TestTamperDetection(t *testing.T) {
	key := testKey(t, 1)
	enc, err := Encrypt(key, "smtp_password", "hunter2")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(enc, Prefix))
	for _, pos := range []int{0, 11, 12, len(raw) / 2, len(raw) - 1} { // nonce, ciphertext and tag
		b := append([]byte(nil), raw...)
		b[pos] ^= 0x01
		tampered := Prefix + base64.StdEncoding.EncodeToString(b)
		if _, err := Decrypt(key, "smtp_password", tampered); !errors.Is(err, ErrDecrypt) {
			t.Errorf("flipped byte %d: err = %v", pos, err)
		}
	}
	for name, v := range map[string]string{
		"truncated":   Prefix + base64.StdEncoding.EncodeToString(raw[:10]),
		"bad base64":  Prefix + "!!!",
		"empty":       Prefix,
		"tag removed": Prefix + base64.StdEncoding.EncodeToString(raw[:len(raw)-16]),
	} {
		if _, err := Decrypt(key, "smtp_password", v); !errors.Is(err, ErrDecrypt) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestWrongKeyAndKeySize(t *testing.T) {
	enc, _ := Encrypt(testKey(t, 1), "n", "secret")
	if _, err := Decrypt(testKey(t, 2), "n", enc); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("wrong key: %v", err)
	}
	for _, size := range []int{0, 16, 24, 31, 33} {
		if _, err := Encrypt(make([]byte, size), "n", "x"); err == nil {
			t.Errorf("Encrypt accepted a %d-byte key", size)
		}
		if _, err := Decrypt(make([]byte, size), "n", enc); err == nil {
			t.Errorf("Decrypt accepted a %d-byte key", size)
		}
	}
}

func TestFreshNonces(t *testing.T) {
	key := testKey(t, 3)
	seen := map[string]bool{}
	for i := 0; i < 50; i++ {
		enc, err := Encrypt(key, "n", "same plaintext")
		if err != nil {
			t.Fatal(err)
		}
		if seen[enc] {
			t.Fatal("identical ciphertexts: nonce reused")
		}
		seen[enc] = true
	}
	empty, _ := Encrypt(key, "n", "")
	if got, err := Decrypt(key, "n", empty); err != nil || got != "" {
		t.Fatalf("empty plaintext round trip: %q %v", got, err)
	}
}

func TestKeyFilePermissionsTightened(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secret.key")
	key, err := LoadOrCreateKey(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	again, err := LoadOrCreateKey(path)
	if err != nil || !bytes.Equal(again, key) {
		t.Fatalf("reload: %v", err)
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v not tightened", st.Mode().Perm())
	}
}

func TestConcurrentKeyCreation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "secret.key")
	var wg sync.WaitGroup
	keys := make([][]byte, 8)
	errs := make([]error, 8)
	for i := range keys {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			keys[i], errs[i] = LoadOrCreateKey(path)
		}(i)
	}
	wg.Wait()
	for i := range keys {
		if errs[i] != nil {
			t.Fatalf("goroutine %d: %v", i, errs[i])
		}
		if !bytes.Equal(keys[i], keys[0]) {
			t.Fatal("concurrent creation produced different keys")
		}
	}
	final, err := LoadOrCreateKey(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(keys[0], final) {
		t.Fatal("returned key is not the stored one")
	}
	if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) != 1 {
		t.Fatalf("temporary files left behind: %v", entries)
	}
}
