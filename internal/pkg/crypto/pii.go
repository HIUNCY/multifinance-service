package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
)

const (
	aes256KeySize  = 32
	minHMACKeySize = 32
)

// PIICipher provides authenticated AES-256-GCM encryption and HMAC-SHA256 blind indexing
// for sensitive personal data such as Indonesian NIK (OWASP A02).
type PIICipher struct {
	aead    cipher.AEAD
	hmacKey []byte
}

// NewPIICipher constructs a PIICipher with a 32-byte AES-256 key and an HMAC key (>= 32 bytes).
func NewPIICipher(encKey, hmacKey []byte) (*PIICipher, error) {
	if len(encKey) != aes256KeySize {
		return nil, fmt.Errorf("AES-256 encryption key must be exactly %d bytes, got %d", aes256KeySize, len(encKey))
	}
	if len(hmacKey) < minHMACKeySize {
		return nil, fmt.Errorf("HMAC key must be at least %d bytes, got %d", minHMACKeySize, len(hmacKey))
	}

	encKeyCopy := make([]byte, len(encKey))
	copy(encKeyCopy, encKey)
	hmacKeyCopy := make([]byte, len(hmacKey))
	copy(hmacKeyCopy, hmacKey)

	block, err := aes.NewCipher(encKeyCopy)
	if err != nil {
		return nil, fmt.Errorf("init AES cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("init AES-GCM: %w", err)
	}

	return &PIICipher{
		aead:    aead,
		hmacKey: hmacKeyCopy,
	}, nil
}

// Encrypt encrypts plaintext using AES-256-GCM with a fresh cryptographically random 12-byte nonce.
// Output format: base64(nonce || ciphertext || tag).
func (c *PIICipher) Encrypt(plaintext string) (string, error) {
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("generate GCM nonce: %w", err)
	}
	sealed := c.aead.Seal(nonce, nonce, []byte(plaintext), nil)
	return base64.StdEncoding.EncodeToString(sealed), nil
}

// Decrypt authenticates and decrypts a base64-encoded AES-256-GCM payload produced by Encrypt.
func (c *PIICipher) Decrypt(encoded string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", fmt.Errorf("decode ciphertext base64: %w", err)
	}

	nonceSize := c.aead.NonceSize()
	if len(raw) < nonceSize {
		return "", errors.New("ciphertext payload too short")
	}

	nonce, ciphertext := raw[:nonceSize], raw[nonceSize:]
	plaintext, err := c.aead.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return "", fmt.Errorf("decrypt AES-GCM payload: %w", err)
	}
	return string(plaintext), nil
}

// BlindIndex computes a deterministic 64-character hex HMAC-SHA256 digest of trimmed plaintext
// for unique indexing and equality lookups without exposing raw PII in the database.
func (c *PIICipher) BlindIndex(plaintext string) string {
	normalized := strings.TrimSpace(plaintext)
	mac := hmac.New(sha256.New, c.hmacKey)
	mac.Write([]byte(normalized))
	return hex.EncodeToString(mac.Sum(nil))
}
