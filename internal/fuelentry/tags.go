package fuelentry

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// MaxTagsPerEntry bounds the number of tags attached to one fuel entry.
	MaxTagsPerEntry = 20
	// MaxTagLength bounds one tag name in UTF-8 runes.
	MaxTagLength = 50
)

// ErrInvalidTag identifies a malformed, overlong, or excessive tag list.
var ErrInvalidTag = errors.New("fuel entry: invalid tag")

// ParseTagInput splits a comma-separated tag input string into normalized tags.
// Empty segments between commas (for example trailing commas) are ignored.
func ParseTagInput(raw string) ([]string, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	parts := strings.Split(raw, ",")
	candidates := make([]string, 0, len(parts))
	for _, part := range parts {
		trimmed := strings.TrimSpace(part)
		if trimmed == "" {
			continue
		}
		candidates = append(candidates, trimmed)
	}
	return NormalizeTags(candidates)
}

// NormalizeTags validates, trims, and case-insensitively deduplicates tags.
func NormalizeTags(raw []string) ([]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	seen := make(map[string]struct{}, len(raw))
	normalized := make([]string, 0, len(raw))
	for _, item := range raw {
		tag, err := NormalizeTag(item)
		if err != nil {
			return nil, err
		}
		key := strings.ToLower(tag)
		if _, exists := seen[key]; exists {
			continue
		}
		if len(normalized) >= MaxTagsPerEntry {
			return nil, fmt.Errorf("%w: at most %d tags are allowed", ErrInvalidTag, MaxTagsPerEntry)
		}
		seen[key] = struct{}{}
		normalized = append(normalized, tag)
	}
	return normalized, nil
}

// NormalizeTag validates and trims a single tag name.
func NormalizeTag(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("%w: tag cannot be empty", ErrInvalidTag)
	}
	if utf8.RuneCountInString(trimmed) > MaxTagLength {
		return "", fmt.Errorf("%w: tag exceeds %d characters", ErrInvalidTag, MaxTagLength)
	}
	for _, ch := range trimmed {
		if ch == ',' || ch == '|' || unicode.IsControl(ch) {
			return "", fmt.Errorf("%w: tag cannot contain commas, pipes, or control characters", ErrInvalidTag)
		}
	}
	return trimmed, nil
}
