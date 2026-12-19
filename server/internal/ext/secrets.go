// Sealing of secrets (social access tokens) at rest with AES-256-GCM.
//
// The key comes from EXT_SECRETS_KEY. Any string of at least 32 characters is
// accepted and stretched with SHA-256, so operators can paste a random
// passphrase instead of producing exactly 32 raw bytes.
package ext

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

// secretsKeyEnv names the environment variable holding the sealing key.
const secretsKeyEnv = "EXT_SECRETS_KEY"

// minSecretsKeyLength is the shortest accepted key; shorter ones are guessable.
const minSecretsKeyLength = 32

// ErrSecretsNotConfigured means EXT_SECRETS_KEY is unset, so nothing can be sealed.
var ErrSecretsNotConfigured = errors.New("defina EXT_SECRETS_KEY (32 caracteres ou mais) no servidor para guardar tokens")

// SecretBox seals and opens small secrets.
type SecretBox struct {
	aead cipher.AEAD
}

// NewSecretBox builds a box from a passphrase.
//
// It returns ErrSecretsNotConfigured for an empty key and a descriptive error
// for a key that is too short.
func NewSecretBox(passphrase string) (*SecretBox, error) {
	passphrase = strings.TrimSpace(passphrase)
	if passphrase == "" {
		return nil, ErrSecretsNotConfigured
	}
	if len(passphrase) < minSecretsKeyLength {
		return nil, fmt.Errorf("%s precisa ter pelo menos %d caracteres", secretsKeyEnv, minSecretsKeyLength)
	}
	key := sha256.Sum256([]byte(passphrase))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &SecretBox{aead: aead}, nil
}

// SecretBoxFromEnv builds a box from EXT_SECRETS_KEY.
func SecretBoxFromEnv() (*SecretBox, error) {
	return NewSecretBox(os.Getenv(secretsKeyEnv))
}

// Seal encrypts plain. The random nonce is prepended to the ciphertext.
func (b *SecretBox) Seal(plain string) ([]byte, error) {
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	return b.aead.Seal(nonce, nonce, []byte(plain), nil), nil
}

// Open decrypts what Seal produced. It fails if the data was altered or was
// sealed with another key.
func (b *SecretBox) Open(sealed []byte) (string, error) {
	n := b.aead.NonceSize()
	if len(sealed) < n+b.aead.Overhead() {
		return "", errors.New("segredo corrompido")
	}
	plain, err := b.aead.Open(nil, sealed[:n], sealed[n:], nil)
	if err != nil {
		return "", errors.New("não foi possível abrir o segredo: a EXT_SECRETS_KEY mudou ou o dado foi alterado")
	}
	return string(plain), nil
}
