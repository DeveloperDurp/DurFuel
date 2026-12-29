package security

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

// ErrETagMismatch signals a missing, malformed, or stale strong validator.
var ErrETagMismatch = errors.New("if-match precondition failed")

// ETag formats a row version as a strong quoted entity tag.
func ETag(rowVersion int64) string { return `"` + strconv.FormatInt(rowVersion, 10) + `"` }

// ParseIfMatch parses a single strong row-version validator from a request.
func ParseIfMatch(request *http.Request) (int64, error) {
	return ParseETag(request.Header.Get("If-Match"))
}

// ParseETag parses one strong row-version validator.
func ParseETag(value string) (int64, error) {
	value = strings.TrimSpace(value)
	if len(value) < 3 || value[0] != '"' || value[len(value)-1] != '"' {
		return 0, fmt.Errorf("%w: malformed", ErrETagMismatch)
	}
	version, err := strconv.ParseInt(value[1:len(value)-1], 10, 64)
	if err != nil || version < 1 || value != ETag(version) {
		return 0, fmt.Errorf("%w: malformed", ErrETagMismatch)
	}
	return version, nil
}
