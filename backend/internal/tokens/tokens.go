// Package tokens owns the Work Index token format: "dlt_" followed by 43
// base64url characters (32 random bytes). Only the SHA-256 hash of a token is
// stored (api_tokens.token_hash), with its last four characters as a hint.
package tokens

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
)

// Prefix starts every token.
const Prefix = "dlt_"

// Generate returns a new token, its stored hash, and its hint.
func Generate() (token, hash, hint string, err error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", "", "", err
	}
	token = Prefix + base64.RawURLEncoding.EncodeToString(b[:])
	return token, Hash(token), Hint(token), nil
}

// Hash returns the lowercase hex SHA-256 of token.
func Hash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// Hint returns the last four characters of token.
func Hint(token string) string {
	if len(token) <= 4 {
		return token
	}
	return token[len(token)-4:]
}

// EqualHash compares two hex hashes in constant time.
func EqualHash(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}
