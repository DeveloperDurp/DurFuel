package auth

import (
	"errors"
	"net/mail"
	"strings"
)

// ErrInvalidEmail identifies an email that cannot be normalized.
var ErrInvalidEmail = errors.New("invalid email")

// Email is a normalized email address.
type Email struct{ value string }

// NewEmail parses and normalizes an email address.
func NewEmail(raw string) (Email, error) {
	value := strings.ToLower(strings.TrimSpace(raw))
	if len(value) == 0 || len(value) > 254 || strings.ContainsAny(value, "\r\n") {
		return Email{}, ErrInvalidEmail
	}
	parsed, err := mail.ParseAddress(value)
	if err != nil || parsed.Address != value || !strings.Contains(value, "@") {
		return Email{}, ErrInvalidEmail
	}
	return Email{value: value}, nil
}

func (e Email) String() string { return e.value }
