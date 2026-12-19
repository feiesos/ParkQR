package platform

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"fmt"
	"io"
)

// Cipher encrypts sensitive at-rest values (currently the fallback phone).
type Cipher struct {
	aead cipher.AEAD
}

// NewCipher derives an AES-256 key from the configured secret, or generates
// and persists a random key in the meta table when no secret is configured.
func NewCipher(db *sql.DB, secret string) (*Cipher, error) {
	var key []byte
	if secret != "" {
		sum := sha256.Sum256([]byte(secret))
		key = sum[:]
	} else {
		var stored string
		err := db.QueryRow(`SELECT value FROM meta WHERE key = 'enc_key'`).Scan(&stored)
		switch {
		case err == nil:
			key, err = base64.RawStdEncoding.DecodeString(stored)
			if err != nil {
				return nil, fmt.Errorf("decode stored key: %w", err)
			}
		case err == sql.ErrNoRows:
			key = make([]byte, 32)
			if _, err := io.ReadFull(rand.Reader, key); err != nil {
				return nil, err
			}
			if _, err := db.Exec(`INSERT INTO meta(key, value) VALUES ('enc_key', ?)`,
				base64.RawStdEncoding.EncodeToString(key)); err != nil {
				return nil, err
			}
		default:
			return nil, err
		}
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Cipher{aead: aead}, nil
}

func (c *Cipher) Encrypt(plain string) ([]byte, error) {
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	return c.aead.Seal(nonce, nonce, []byte(plain), nil), nil
}

func (c *Cipher) Decrypt(blob []byte) (string, error) {
	ns := c.aead.NonceSize()
	if len(blob) < ns {
		return "", fmt.Errorf("ciphertext too short")
	}
	plain, err := c.aead.Open(nil, blob[:ns], blob[ns:], nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}
