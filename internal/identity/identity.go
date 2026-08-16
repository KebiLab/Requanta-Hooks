package identity

import (
	"crypto/rand"
	"encoding/hex"
)

// New returns a cryptographically random lowercase hexadecimal identifier.
func New(byteLength int) (string, error) {
	value := make([]byte, byteLength)
	if _, err := rand.Read(value); err != nil {
		return "", err
	}
	return hex.EncodeToString(value), nil
}
