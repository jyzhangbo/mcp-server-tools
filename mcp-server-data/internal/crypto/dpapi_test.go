package crypto

import (
	"strings"
	"testing"
)

func TestEncryptDecryptRoundTrip(t *testing.T) {
	secret := "s3cr3t!@#中文密码"
	enc, err := Encrypt(secret)
	if err != nil {
		t.Fatalf("Encrypt failed: %v", err)
	}
	if !strings.HasPrefix(enc, "dpapi:") {
		t.Fatalf("expected dpapi: prefix, got %q", enc)
	}
	if strings.Contains(enc, secret) {
		t.Fatalf("encrypted value must not contain plaintext")
	}
	dec, err := Decrypt(enc)
	if err != nil {
		t.Fatalf("Decrypt failed: %v", err)
	}
	if dec != secret {
		t.Fatalf("expected %q, got %q", secret, dec)
	}
}

func TestDecryptRejectsInvalidPrefix(t *testing.T) {
	if _, err := Decrypt("plain:abc"); err == nil {
		t.Fatalf("expected error for invalid prefix")
	}
	if _, err := Decrypt(""); err == nil {
		t.Fatalf("expected error for empty ciphertext")
	}
}
