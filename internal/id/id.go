// Package id makes the identifiers and secrets of the instance.
package id

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/binary"
	"time"
)

var alphabet = base32.NewEncoding("0123456789abcdefghjkmnpqrstvwxyz").WithPadding(base32.NoPadding)

// New returns prefix, an underscore and 26 characters that sort by time:
// 48 bits of milliseconds and 80 random bits.
func New(prefix string) string {
	var b [16]byte
	binary.BigEndian.PutUint64(b[:8], uint64(time.Now().UnixMilli())<<16) //nolint:gosec // G115: a time after 1970
	_, _ = rand.Read(b[6:])
	return prefix + "_" + alphabet.EncodeToString(b[:])
}

// Secret returns prefix and 256 random bits as text.
func Secret(prefix string) string {
	var b [32]byte
	_, _ = rand.Read(b[:])
	return prefix + alphabet.EncodeToString(b[:])
}

// Hash is what the database keeps of a secret that Secret made. The input
// has 256 bits of entropy, so a plain SHA-256 cannot be searched.
func Hash(secret string) []byte {
	sum := sha256.Sum256([]byte(secret))
	return sum[:]
}
