package v1

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"time"
)

// ErrInvalidCursor identifies a malformed, expired, or tampered cursor.
var ErrInvalidCursor = errors.New("invalid cursor")

// Cursor is the opaque pagination state signed by CursorCodec.
type Cursor struct {
	Key     string `json:"key"`
	Version int64  `json:"version"`
	Expires int64  `json:"expires"`
}

// CursorCodec signs and verifies opaque pagination cursors.
type CursorCodec struct {
	nowUnix    int64
	lifeSecond int64
	key        [32]byte
}

// NewCursorCodec constructs a cursor codec with a fixed verification clock.
func NewCursorCodec(key []byte, now time.Time, life time.Duration) CursorCodec {
	return CursorCodec{key: sha256.Sum256(key), nowUnix: now.Unix(), lifeSecond: int64(life / time.Second)}
}

// Encode signs a cursor and returns its URL-safe representation.
func (codec CursorCodec) Encode(cursor Cursor) (string, error) {
	cursor.Expires = codec.nowUnix + codec.lifeSecond
	body, err := json.Marshal(cursor)
	if err != nil {
		return "", err
	}
	tag := codec.sign(body)
	return base64.RawURLEncoding.EncodeToString(append(body, tag...)), nil
}

// Decode verifies and parses a URL-safe cursor.
func (codec CursorCodec) Decode(value string) (Cursor, error) {
	data, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil || len(data) <= sha256.Size {
		return Cursor{}, ErrInvalidCursor
	}
	body, tag := data[:len(data)-sha256.Size], data[len(data)-sha256.Size:]
	if !hmac.Equal(tag, codec.sign(body)) {
		return Cursor{}, ErrInvalidCursor
	}
	var cursor Cursor
	if err = json.Unmarshal(body, &cursor); err != nil || cursor.Key == "" || cursor.Expires < codec.nowUnix {
		return Cursor{}, ErrInvalidCursor
	}
	return cursor, nil
}

func (codec CursorCodec) sign(body []byte) []byte {
	mac := hmac.New(sha256.New, codec.key[:])
	if _, err := mac.Write(body); err != nil {
		return nil
	}
	return mac.Sum(nil)
}
