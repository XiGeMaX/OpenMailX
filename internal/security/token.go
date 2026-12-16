package security

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"
)

func RandomBytes(size int) ([]byte, error) {
	value := make([]byte, size)
	if _, err := rand.Read(value); err != nil {
		return nil, fmt.Errorf("reading cryptographic randomness: %w", err)
	}
	return value, nil
}

func NewID(prefix string) (string, error) {
	value, err := RandomBytes(16)
	if err != nil {
		return "", err
	}
	// UUID-shaped IDs make logs and database rows easy to recognize without
	// coupling the public contract to a particular UUID package.
	value[6] = (value[6] & 0x0f) | 0x70
	value[8] = (value[8] & 0x3f) | 0x80
	encoded := hex.EncodeToString(value)
	return prefix + "_" + encoded[0:8] + "-" + encoded[8:12] + "-" + encoded[12:16] + "-" + encoded[16:20] + "-" + encoded[20:32], nil
}

func NewToken(prefix string) (token, tokenPrefix, tokenHash string, err error) {
	value, err := RandomBytes(32)
	if err != nil {
		return "", "", "", err
	}
	token = prefix + "_" + base64.RawURLEncoding.EncodeToString(value)
	tokenPrefix = token[:min(len(token), 12)]
	tokenHash = HashToken(token)
	return token, tokenPrefix, tokenHash, nil
}

func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func TokenMatches(token, expectedHash string) bool {
	actual := HashToken(strings.TrimSpace(token))
	left, err := hex.DecodeString(actual)
	if err != nil {
		return false
	}
	right, err := hex.DecodeString(expectedHash)
	if err != nil || len(left) != len(right) {
		return false
	}
	return subtle.ConstantTimeCompare(left, right) == 1
}
