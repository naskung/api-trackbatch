package backoffice

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
)

var hashIterations = 600000

const (
	MinPasswordLength = 10
	maxPasswordLength = 200
	hashPrefix        = "pbkdf2-sha256"
)

var (
	ErrWeakPassword = errors.New("password must be 10 to 200 characters")
	ErrBadUsername  = errors.New("username must be 3 to 64 letters, digits, dots, dashes or underscores")
	ErrBadRole      = errors.New("unknown role")
)

const (
	RoleOwner   = "owner"
	RoleAdmin   = "admin"
	RoleSupport = "support"
)

var Roles = []string{RoleOwner, RoleAdmin, RoleSupport}

func ValidRole(role string) bool {
	return role == RoleOwner || role == RoleAdmin || role == RoleSupport
}

func ValidUsername(name string) bool {
	if len(name) < 3 || len(name) > 64 {
		return false
	}
	for _, r := range name {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

func ValidPassword(password string) bool {
	n := utf8.RuneCountInString(password)
	return n >= MinPasswordLength && n <= maxPasswordLength
}

func HashPassword(password string) (string, error) {
	if !ValidPassword(password) {
		return "", ErrWeakPassword
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key, err := pbkdf2.Key(sha256.New, password, salt, hashIterations, 32)
	if err != nil {
		return "", err
	}
	return strings.Join([]string{
		hashPrefix, strconv.Itoa(hashIterations),
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key),
	}, "$"), nil
}

func CheckPassword(encoded, password string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 || parts[0] != hashPrefix {
		return false
	}
	iterations, err := strconv.Atoi(parts[1])
	if err != nil || iterations < 1 {
		return false
	}
	salt, errSalt := base64.RawStdEncoding.DecodeString(parts[2])
	want, errKey := base64.RawStdEncoding.DecodeString(parts[3])
	if errSalt != nil || errKey != nil || len(want) == 0 {
		return false
	}
	got, err := pbkdf2.Key(sha256.New, password, salt, iterations, len(want))
	return err == nil && subtle.ConstantTimeCompare(got, want) == 1
}

var decoyHash = sync.OnceValue(func() string {
	hash, _ := HashPassword("decoy-password-for-timing")
	return hash
})
