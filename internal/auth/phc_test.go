package auth_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"gitlab.com/fueltracker/fueltracker/internal/auth"
)

func TestParsePasswordHash_rejects_malformed_or_unsafe_parameters(t *testing.T) {
	hash, err := auth.NewPasswordHasher(auth.PasswordParameters{Memory: 8192, Iterations: 1, Parallelism: 1}).Hash("password")
	require.NoError(t, err)
	encoded := hash.String()
	_, err = auth.ParsePasswordHash(encoded)
	require.NoError(t, err)
	for _, change := range [][2]string{
		{"$argon", "bad$argon"},
		{"m=", ""},
		{"t=", ""},
		{"p=", ""},
		{"8192", "0"},
		{"t=1", "t=0"},
		{"p=1", "p=0"},
		{"8192", "4294967295"},
		{"t=1", "t=4294967295"},
		{"p=1", "p=256"},
		{strings.Split(encoded, "$")[4], ""},
		{"p=1$", "p=1$\n"},
	} {
		_, err = auth.ParsePasswordHash(strings.Replace(encoded, change[0], change[1], 1))
		require.ErrorIs(t, err, auth.ErrInvalidPasswordHash, "replacement %q", change)
	}
}
