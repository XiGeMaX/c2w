package auth

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// MinimumUsernameLength is the minimum accepted administrator username length.
	MinimumUsernameLength = 2
	maximumUsernameLength = 64
)

// NormalizeUsername validates and canonicalizes an administrator username.
func NormalizeUsername(value string) (string, error) {
	username := strings.ToLower(strings.TrimSpace(value))
	length := utf8.RuneCountInString(username)
	if length < MinimumUsernameLength || length > maximumUsernameLength {
		return "", errors.New("username must contain between 2 and 64 characters")
	}
	for _, character := range username {
		if unicode.IsSpace(character) || unicode.IsControl(character) {
			return "", errors.New("username must not contain spaces or control characters")
		}
	}

	return username, nil
}
