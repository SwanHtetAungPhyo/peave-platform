package apikey

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"strings"
)

const prefix, idLen, secretLen = "gk_", 12, 26

func New() (key, id string, hash []byte) {
	id = rand.Text()[:idLen]
	secret := rand.Text()
	return prefix + id + "_" + secret, id, digest(secret)
}

func Parse(key string) (id, secret string, ok bool) {
	rest, ok := strings.CutPrefix(key, prefix)
	if !ok {
		return "", "", false
	}
	id, secret, ok = strings.Cut(rest, "_")

	if !ok || len(id) != idLen || len(secret) != secretLen {
		return "", "", false
	}
	return id, secret, true
}

// Matches compares in constant time.
func Matches(secret string, hash []byte) bool {
	return subtle.ConstantTimeCompare(digest(secret), hash) == 1
}

func digest(secret string) []byte {
	sum := sha256.Sum256([]byte(secret))
	return sum[:]
}
