package crypto

import (
	"encoding/base64"
	"encoding/hex"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

const (
	devEncKeyHex  = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	devHMACKeyHex = "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
)

func newTestPIICipher(t *testing.T) *PIICipher {
	t.Helper()
	encKey, err := hex.DecodeString(devEncKeyHex)
	if err != nil {
		t.Fatalf("decode enc key: %v", err)
	}
	hmacKey, err := hex.DecodeString(devHMACKeyHex)
	if err != nil {
		t.Fatalf("decode hmac key: %v", err)
	}
	c, err := NewPIICipher(encKey, hmacKey)
	if err != nil {
		t.Fatalf("NewPIICipher: %v", err)
	}
	return c
}

func TestBcryptHasher(t *testing.T) {
	if _, err := NewBcryptHasher(2); err == nil {
		t.Fatal("expected error for bcrypt cost below minimum")
	}
	if _, err := NewBcryptHasher(40); err == nil {
		t.Fatal("expected error for bcrypt cost above maximum")
	}

	hasher, err := NewBcryptHasher(bcrypt.MinCost)
	if err != nil {
		t.Fatalf("NewBcryptHasher: %v", err)
	}

	if _, err := hasher.Hash(""); err == nil {
		t.Fatal("expected error when hashing empty password")
	}

	hash, err := hasher.Hash("StrongP@ssword123")
	if err != nil {
		t.Fatalf("Hash: %v", err)
	}
	if hash == "StrongP@ssword123" {
		t.Fatal("hash must not equal plaintext")
	}
	if err := hasher.Compare(hash, "StrongP@ssword123"); err != nil {
		t.Errorf("expected password match, got %v", err)
	}
	if err := hasher.Compare(hash, "WrongPassword"); err == nil {
		t.Errorf("expected mismatch error for wrong password")
	}
	if err := hasher.Compare(hash, ""); err == nil {
		t.Errorf("expected mismatch error for empty password")
	}
}

func TestNewPIICipher_KeyValidation(t *testing.T) {
	valid32 := make([]byte, 32)

	if _, err := NewPIICipher(make([]byte, 16), valid32); err == nil {
		t.Error("expected error for 16-byte AES key")
	}
	if _, err := NewPIICipher(valid32, make([]byte, 16)); err == nil {
		t.Error("expected error for short HMAC key")
	}
}

func TestPIICipher_EncryptDecrypt_RandomNonceAndTamperDetection(t *testing.T) {
	c := newTestPIICipher(t)
	nik := "3171011405920001"

	ct1, err := c.Encrypt(nik)
	if err != nil {
		t.Fatalf("Encrypt 1: %v", err)
	}
	ct2, err := c.Encrypt(nik)
	if err != nil {
		t.Fatalf("Encrypt 2: %v", err)
	}
	if ct1 == ct2 {
		t.Fatalf("expected distinct ciphertexts due to random nonce, got identical %q", ct1)
	}

	pt1, err := c.Decrypt(ct1)
	if err != nil || pt1 != nik {
		t.Fatalf("Decrypt 1 = (%q, %v), want (%q, nil)", pt1, err, nik)
	}
	pt2, err := c.Decrypt(ct2)
	if err != nil || pt2 != nik {
		t.Fatalf("Decrypt 2 = (%q, %v), want (%q, nil)", pt2, err, nik)
	}

	// Tamper with ciphertext byte
	raw, _ := base64.StdEncoding.DecodeString(ct1)
	raw[len(raw)-1] ^= 0xFF
	tampered := base64.StdEncoding.EncodeToString(raw)
	if _, err := c.Decrypt(tampered); err == nil {
		t.Error("expected authentication failure on tampered ciphertext")
	}

	// Invalid base64 & short payload
	if _, err := c.Decrypt("!!!not-base64!!!"); err == nil {
		t.Error("expected error on invalid base64")
	}
	if _, err := c.Decrypt(base64.StdEncoding.EncodeToString([]byte("short"))); err == nil {
		t.Error("expected error on truncated payload")
	}
}

func TestPIICipher_BlindIndex(t *testing.T) {
	c := newTestPIICipher(t)

	h1 := c.BlindIndex("3171011405920001")
	h2 := c.BlindIndex("  3171011405920001  ")
	h3 := c.BlindIndex("3273026211940002")

	if len(h1) != 64 {
		t.Errorf("expected 64-char hex HMAC-SHA256 digest, got len=%d", len(h1))
	}
	if h1 != h2 {
		t.Errorf("expected deterministic normalized blind index: %q != %q", h1, h2)
	}
	if h1 == h3 {
		t.Errorf("expected distinct blind indexes for distinct NIKs")
	}
}

func TestPIICipher_MatchesSeedSQLValues(t *testing.T) {
	c := newTestPIICipher(t)

	seeds := []struct {
		name     string
		enc      string
		hash     string
		wantNIK  string
	}{
		{
			name:    "Budi",
			enc:     "GIJUsiBV7rrw+Xb0YJX8rMaJkG0X9jkOJXsqLiF+O6P4m5Zx6FW6HVKV6r0=",
			hash:    "afe918c393b3b7b8623cdb516253305060eef808e82f9556fd8f5df215933308",
			wantNIK: "3171011405920001",
		},
		{
			name:    "Annisa",
			enc:     "QUZqm4+JDUXRQBQocwPdmeeqviYrogNzNLa5sn7poUmm6Lrhdy2K7dTzqH4=",
			hash:    "b8acd4d684fa546a255f9e6513c5c389d4815cc8f066f787a84d51b20b274aeb",
			wantNIK: "3273026211940002",
		},
	}

	for _, s := range seeds {
		t.Run(s.name, func(t *testing.T) {
			gotNIK, err := c.Decrypt(s.enc)
			if err != nil {
				t.Fatalf("Decrypt(%s): %v", s.name, err)
			}
			if gotNIK != s.wantNIK {
				t.Errorf("Decrypt(%s) = %q, want %q", s.name, gotNIK, s.wantNIK)
			}
			if gotHash := c.BlindIndex(gotNIK); gotHash != s.hash {
				t.Errorf("BlindIndex(%s) = %q, want %q", s.name, gotHash, s.hash)
			}
		})
	}
}
