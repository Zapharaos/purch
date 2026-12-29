// Package secrets encrypts the few values stored reversibly in the database (TOTP secrets,
// SSO client secret) with AES-256-GCM and the key auth.encryption_key.
package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"

	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/spf13/viper"
)

// DevKey is the insecure default of config.yaml, refused in production.
const DevKey = "cHVyY2gtZGV2LWtleS1SRVBMQUNFLUlOLVBST0RFTlY="

const keySize = 32

var (
	// ErrUnavailable is returned when no usable key is configured: the features storing a secret are off.
	ErrUnavailable = errors.New("encryption-key-missing")
	errCorrupted   = errors.New("secrets: cannot decrypt value (wrong key or corrupted data)")
)

func cipherFromConfig() (cipher.AEAD, error) {
	encoded := viper.GetString("auth.encryption_key")
	if encoded == DevKey && utils.IsProduction() {
		return nil, ErrUnavailable
	}
	key, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(key) != keySize {
		return nil, ErrUnavailable
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// Available reports whether a usable encryption key is configured.
func Available() bool {
	_, err := cipherFromConfig()
	return err == nil
}

// Encrypt returns nonce||ciphertext. aad binds the value to its owner: decrypting it
// for another one fails.
func Encrypt(plaintext, aad string) ([]byte, error) {
	aead, err := cipherFromConfig()
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return aead.Seal(nonce, nonce, []byte(plaintext), []byte(aad)), nil
}

// Decrypt reverses Encrypt.
func Decrypt(data []byte, aad string) (string, error) {
	aead, err := cipherFromConfig()
	if err != nil {
		return "", err
	}
	if len(data) < aead.NonceSize() {
		return "", errCorrupted
	}
	plaintext, err := aead.Open(nil, data[:aead.NonceSize()], data[aead.NonceSize():], []byte(aad))
	if err != nil {
		return "", errCorrupted
	}
	return string(plaintext), nil
}
