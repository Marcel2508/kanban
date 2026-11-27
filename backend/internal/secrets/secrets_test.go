package secrets

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEncryptDecryptRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secret.key")
	key, err := LoadOrCreateKey(path)
	if err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(path); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("key file mode: %v %v", st, err)
	}
	again, err := LoadOrCreateKey(path)
	if err != nil || string(again) != string(key) {
		t.Fatal("key not stable across loads")
	}
	enc, err := Encrypt(key, "smtp_password", "hunter2")
	if err != nil || !IsEncrypted(enc) {
		t.Fatalf("encrypt: %q %v", enc, err)
	}
	if got, err := Decrypt(key, "smtp_password", enc); err != nil || got != "hunter2" {
		t.Fatalf("decrypt: %q %v", got, err)
	}
	if _, err := Decrypt(key, "oidc_client_secret", enc); err == nil {
		t.Fatal("ciphertext accepted under another setting name")
	}
	if _, err := Decrypt(key, "smtp_password", "plain"); err == nil {
		t.Fatal("unencrypted value accepted")
	}
}

func TestCorruptKeyFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secret.key")
	if err := os.WriteFile(path, []byte("nope\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadOrCreateKey(path); err == nil {
		t.Fatal("corrupt key accepted")
	}
}
