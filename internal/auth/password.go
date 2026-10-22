// Package auth provides password hashing and opaque token helpers.
package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
)

const (
	// DefaultAdminUsername is the administrator login created on first start.
	DefaultAdminUsername = "admin"
	// DefaultAdminPassword is the initial password created on first start.
	DefaultAdminPassword = "admin123"

	// MinimumPasswordLength is the minimum accepted administrator password length.
	MinimumPasswordLength = 6

	argonMemory      = 64 * 1024
	argonIterations  = 3
	argonParallelism = 2
	argonSaltLength  = 16
	argonKeyLength   = 32
)

var (
	errInvalidHash = errors.New("invalid password hash")
	errHashVersion = errors.New("unsupported password hash version")
)

// HashPassword derives an Argon2id hash encoded with its parameters.
func HashPassword(password string) (string, error) {
	if password == "" {
		return "", errors.New("password must not be empty")
	}

	salt := make([]byte, argonSaltLength)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generating password salt: %w", err)
	}

	key := argon2.IDKey(
		[]byte(password),
		salt,
		argonIterations,
		argonMemory,
		argonParallelism,
		argonKeyLength,
	)

	encoding := base64.RawStdEncoding
	encoded := fmt.Sprintf(
		"$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version,
		argonMemory,
		argonIterations,
		argonParallelism,
		encoding.EncodeToString(salt),
		encoding.EncodeToString(key),
	)

	return encoded, nil
}

// VerifyPassword checks a password against an encoded Argon2id hash.
func VerifyPassword(password, encoded string) (bool, error) {
	params, salt, expected, err := parseHash(encoded)
	if err != nil {
		return false, err
	}

	actual := argon2.IDKey(
		[]byte(password),
		salt,
		params.iterations,
		params.memory,
		params.parallelism,
		uint32(len(expected)),
	)

	return subtle.ConstantTimeCompare(actual, expected) == 1, nil
}

// GenerateToken returns a URL-safe cryptographically random token.
func GenerateToken(byteLength int) (string, error) {
	if byteLength < 16 {
		return "", errors.New("token length must be at least 16 bytes")
	}

	raw := make([]byte, byteLength)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generating token: %w", err)
	}

	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// HashToken returns a stable SHA-256 digest for storing opaque tokens.
func HashToken(token string) string {
	digest := sha256.Sum256([]byte(token))
	return base64.RawURLEncoding.EncodeToString(digest[:])
}

// GenerateAccessCode creates an eight-character code without ambiguous glyphs.
func GenerateAccessCode() (string, error) {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

	raw := make([]byte, 8)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generating access code: %w", err)
	}

	var builder strings.Builder
	builder.Grow(len(raw))
	for _, value := range raw {
		builder.WriteByte(alphabet[int(value)%len(alphabet)])
	}

	return builder.String(), nil
}

type argonParams struct {
	memory      uint32
	iterations  uint32
	parallelism uint8
}

func parseHash(encoded string) (argonParams, []byte, []byte, error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return argonParams{}, nil, nil, errInvalidHash
	}

	version, err := parseUint(parts[2], "v=")
	if err != nil || version != argon2.Version {
		return argonParams{}, nil, nil, errHashVersion
	}

	params, err := parseParams(parts[3])
	if err != nil {
		return argonParams{}, nil, nil, err
	}

	encoding := base64.RawStdEncoding
	salt, err := encoding.DecodeString(parts[4])
	if err != nil {
		return argonParams{}, nil, nil, errInvalidHash
	}

	expected, err := encoding.DecodeString(parts[5])
	if err != nil {
		return argonParams{}, nil, nil, errInvalidHash
	}

	return params, salt, expected, nil
}

func parseParams(value string) (argonParams, error) {
	var (
		params argonParams
		memory uint64
		iter   uint64
		par    uint64
		err    error
	)

	items := strings.Split(value, ",")
	if len(items) != 3 {
		return argonParams{}, errInvalidHash
	}

	if memory, err = parseUint(items[0], "m="); err != nil {
		return argonParams{}, err
	}
	if iter, err = parseUint(items[1], "t="); err != nil {
		return argonParams{}, err
	}
	if par, err = parseUint(items[2], "p="); err != nil {
		return argonParams{}, err
	}

	if memory > uint64(^uint32(0)) || iter > uint64(^uint32(0)) || par > uint64(^uint8(0)) {
		return argonParams{}, errInvalidHash
	}

	params.memory = uint32(memory)
	params.iterations = uint32(iter)
	params.parallelism = uint8(par)

	return params, nil
}

func parseUint(value, prefix string) (uint64, error) {
	if !strings.HasPrefix(value, prefix) {
		return 0, errInvalidHash
	}

	parsed, err := strconv.ParseUint(strings.TrimPrefix(value, prefix), 10, 64)
	if err != nil {
		return 0, errInvalidHash
	}

	return parsed, nil
}
