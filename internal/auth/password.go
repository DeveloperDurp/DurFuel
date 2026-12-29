package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
)

const argonKeyLength = 32

// ErrInvalidPasswordHash identifies malformed or unusable password storage.
var ErrInvalidPasswordHash = errors.New("invalid password hash")

// PasswordParameters are the Argon2id work factors.
type PasswordParameters struct {
	Memory      uint32
	Iterations  uint32
	Parallelism uint8
}

// DefaultPasswordParameters returns the current password policy.
func DefaultPasswordParameters() PasswordParameters {
	return PasswordParameters{Memory: 64 * 1024, Iterations: 3, Parallelism: 2}
}

// PasswordHash is an Argon2id PHC encoded password hash.
type PasswordHash struct{ encoded string }

// String returns the encoded hash for persistence.
func (h PasswordHash) String() string { return h.encoded }

// ParsePasswordHash parses a stored Argon2id PHC string at the storage boundary.
func ParsePasswordHash(encoded string) (PasswordHash, error) {
	if _, _, _, err := parsePasswordHash(encoded); err != nil {
		return PasswordHash{}, err
	}
	return PasswordHash{encoded: encoded}, nil
}

// PasswordHasher hashes passwords and verifies stored hashes.
type PasswordHasher struct{ parameters PasswordParameters }

// NewPasswordHasher constructs a hasher with explicit work factors.
func NewPasswordHasher(parameters PasswordParameters) PasswordHasher {
	return PasswordHasher{parameters: parameters}
}

// Hash produces a salted Argon2id PHC string.
func (h PasswordHasher) Hash(password string) (PasswordHash, error) {
	if password == "" || !h.parameters.valid() {
		return PasswordHash{}, ErrInvalidPasswordHash
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return PasswordHash{}, fmt.Errorf("generate password salt: %w", err)
	}
	key := argon2.IDKey([]byte(password), salt, h.parameters.Iterations,
		h.parameters.Memory, h.parameters.Parallelism, argonKeyLength)
	encoded := fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s",
		h.parameters.Memory, h.parameters.Iterations, h.parameters.Parallelism,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key))
	return PasswordHash{encoded: encoded}, nil
}

// Verify compares a password to a stored Argon2id hash.
func (h PasswordHasher) Verify(hash PasswordHash, password string) bool {
	parameters, salt, expected, err := parsePasswordHash(hash.encoded)
	if err != nil {
		return false
	}
	actual := argon2.IDKey([]byte(password), salt, parameters.Iterations,
		parameters.Memory, parameters.Parallelism, argonKeyLength)
	return subtle.ConstantTimeCompare(actual, expected) == 1
}

// Bound work before handing stored parameters to Argon2. The production policy
// uses 64 MiB, three iterations and two lanes.
func (p PasswordParameters) valid() bool {
	return p.Parallelism > 0 && p.Parallelism <= 16 && p.Memory >= 8*uint32(p.Parallelism) &&
		p.Memory <= 256*1024 && p.Iterations > 0 && p.Iterations <= 10
}

func factorDigits(value, prefix string) string {
	digits, ok := strings.CutPrefix(value, prefix)
	if !ok || strings.HasPrefix(digits, "0") {
		return ""
	}
	return digits
}

func parsePasswordHash(encoded string) (PasswordParameters, []byte, []byte, error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || strings.ContainsAny(encoded, "\r\n") ||
		parts[1] != "argon2id" || parts[2] != "v=19" {
		return PasswordParameters{}, nil, nil, ErrInvalidPasswordHash
	}
	values := strings.Split(parts[3], ",")
	if len(values) != 3 {
		return PasswordParameters{}, nil, nil, ErrInvalidPasswordHash
	}
	memory, errMemory := strconv.ParseUint(factorDigits(values[0], "m="), 10, 32)
	iterations, errIterations := strconv.ParseUint(factorDigits(values[1], "t="), 10, 32)
	lanes, errLanes := strconv.ParseUint(factorDigits(values[2], "p="), 10, 8)
	if errMemory != nil || errIterations != nil || errLanes != nil {
		return PasswordParameters{}, nil, nil, ErrInvalidPasswordHash
	}
	parameters := PasswordParameters{Memory: uint32(memory), Iterations: uint32(iterations), Parallelism: uint8(lanes)}
	salt, errSalt := base64.RawStdEncoding.Strict().DecodeString(parts[4])
	expected, errExpected := base64.RawStdEncoding.Strict().DecodeString(parts[5])
	if !parameters.valid() || errSalt != nil || len(salt) == 0 ||
		errExpected != nil || len(expected) != argonKeyLength {
		return PasswordParameters{}, nil, nil, ErrInvalidPasswordHash
	}
	return parameters, salt, expected, nil
}
