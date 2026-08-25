package account

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"

	"gitlab.com/fueltracker/fueltracker/internal/auth"
)

func verificationToken(userID auth.UserID, expiresAt time.Time) (string, auth.TokenRecord, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", auth.TokenRecord{}, fmt.Errorf("generate verification token: %w", err)
	}
	secret := hex.EncodeToString(raw)
	record := auth.TokenRecord{
		Digest: sha256.Sum256([]byte(secret)), Kind: auth.TokenEmailVerification,
		Subject: string(userID), ExpiresAt: expiresAt,
	}
	return secret, record, nil
}

func verificationDigest(secret string) [32]byte {
	return sha256.Sum256([]byte(secret))
}
