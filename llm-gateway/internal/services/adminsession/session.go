// Package adminsession has the passwords and session tokens of admins.
package adminsession

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
)

const (
	// Lifetime is how long an admin stays signed in.
	Lifetime = 8 * time.Hour

	minPasswordLength = 12 // characters; also in api/openapi.yaml
	maxPasswordBytes  = 72 // bcrypt's limit
	cost              = 12
)

// ErrPassword says what a password must look like.
var ErrPassword = errors.New("the password must have at least 12 characters and at most 72 bytes")

// HashPassword returns ErrPassword for a password that is too short or too long.
func HashPassword(password string) (string, error) {
	if utf8.RuneCountInString(password) < minPasswordLength || len(password) > maxPasswordBytes {
		return "", ErrPassword
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), cost)
	return string(hash), err
}

// unknownHash is the hash of a random text, with the same cost as real ones.
const unknownHash = "$2a$12$e154HZO1WlrK6Nf6oG9pcuaoYoaAMPJKq.oRmz3Z3ZZmJL2Kq9ccS"

// PasswordMatches takes as long without a hash as with one, so the time does not
// tell whether the user exists.
func PasswordMatches(hash *string, password string) bool {
	if hash == nil {
		_ = bcrypt.CompareHashAndPassword([]byte(unknownHash), []byte(password))
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(*hash), []byte(password)) == nil
}

// NewToken returns a session token and the hash to store.
func NewToken() (token string, hash []byte) {
	token = rand.Text()
	return token, Hash(token)
}

func Hash(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

type ctxKey struct{}

type session struct {
	userID    string
	tokenHash []byte
}

// With records who is signed in.
func With(ctx context.Context, userID string, tokenHash []byte) context.Context {
	return context.WithValue(ctx, ctxKey{}, session{userID, tokenHash})
}

// UserID is the signed-in admin, or empty.
func UserID(ctx context.Context) string {
	s, _ := ctx.Value(ctxKey{}).(session)
	return s.userID
}

// TokenHash identifies the current session.
func TokenHash(ctx context.Context) []byte {
	s, _ := ctx.Value(ctxKey{}).(session)
	return s.tokenHash
}
