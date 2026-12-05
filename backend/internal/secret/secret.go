// Package secret encrypts values at rest with AES-256-GCM.
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const prefix = "enc:v1:"

type Box struct {
	aead cipher.AEAD
	key  []byte
}

// LoadOrCreate returns a Box using the explicit base64 key when given,
// otherwise reads (or generates) <dataDir>/master.key.
func LoadOrCreate(explicit, dataDir string) (*Box, error) {
	var raw []byte
	if explicit != "" {
		k, err := base64.StdEncoding.DecodeString(strings.TrimSpace(explicit))
		if err != nil {
			return nil, fmt.Errorf("decode ORCHESTRA_MASTER_KEY: %w", err)
		}
		raw = k
	} else {
		path := filepath.Join(dataDir, "master.key")
		b, err := os.ReadFile(path)
		switch {
		case err == nil:
			k, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(b)))
			if err != nil {
				return nil, fmt.Errorf("decode %s: %w", path, err)
			}
			raw = k
		case errors.Is(err, os.ErrNotExist):
			raw = make([]byte, 32)
			if _, err := rand.Read(raw); err != nil {
				return nil, err
			}
			if err := os.WriteFile(path, []byte(base64.StdEncoding.EncodeToString(raw)+"\n"), 0o600); err != nil {
				return nil, fmt.Errorf("write master key: %w", err)
			}
		default:
			return nil, err
		}
	}
	if len(raw) != 32 {
		return nil, fmt.Errorf("master key must be 32 bytes, got %d", len(raw))
	}
	block, err := aes.NewCipher(raw)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Box{aead: aead, key: raw}, nil
}

func (b *Box) Encrypt(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	out := b.aead.Seal(nonce, nonce, []byte(plain), nil)
	return prefix + base64.StdEncoding.EncodeToString(out), nil
}

func (b *Box) Decrypt(enc string) (string, error) {
	if enc == "" {
		return "", nil
	}
	if !strings.HasPrefix(enc, prefix) {
		return "", errors.New("value is not encrypted")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(enc, prefix))
	if err != nil {
		return "", err
	}
	ns := b.aead.NonceSize()
	if len(raw) < ns {
		return "", errors.New("ciphertext too short")
	}
	plain, err := b.aead.Open(nil, raw[:ns], raw[ns:], nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

// DeriveKey returns a purpose-specific 32 byte key (e.g. for signing cookies).
func (b *Box) DeriveKey(purpose string) []byte {
	h := sha256.New()
	h.Write(b.key)
	h.Write([]byte("orchestra:" + purpose))
	return h.Sum(nil)
}
