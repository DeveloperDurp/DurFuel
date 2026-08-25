package domain

import (
	"math/big"
	"strings"
)

const decimalScale = 6

// RawDecimal is untrusted decimal input accepted by a smart constructor.
type RawDecimal string

// Decimal is a non-negative exact decimal value.
type Decimal struct{ value *big.Rat }

// NewDecimal parses a decimal with at most six fractional digits.
func NewDecimal(raw RawDecimal) (Decimal, error) {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return Decimal{}, ErrEmptyValue
	}
	sign := byte('+')
	if text[0] == '+' || text[0] == '-' {
		sign = text[0]
		text = text[1:]
	}
	integer, fraction, err := decimalParts(text, string(raw))
	if err != nil {
		return Decimal{}, err
	}
	if sign == '-' {
		return Decimal{}, fieldError("decimal", ErrNegativeValue, string(raw))
	}
	digits := integer + fraction
	numerator, ok := new(big.Int).SetString(digits, 10)
	if !ok {
		return Decimal{}, fieldError("decimal", ErrDecimalPrecision, string(raw))
	}
	denominator := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(len(fraction))), nil)
	return Decimal{value: new(big.Rat).SetFrac(numerator, denominator)}, nil
}

func decimalParts(text, raw string) (string, string, error) {
	parts := strings.Split(text, ".")
	if len(parts) > 2 || parts[0] == "" {
		return "", "", fieldError("decimal", ErrDecimalPrecision, raw)
	}
	fraction := ""
	if len(parts) == 2 {
		fraction = parts[1]
	}
	if fraction == "" && len(parts) == 2 || len(fraction) > decimalScale {
		return "", "", fieldError("decimal", ErrDecimalPrecision, raw)
	}
	if !decimalDigits(parts[0]) || !decimalDigits(fraction) {
		return "", "", fieldError("decimal", ErrDecimalPrecision, raw)
	}
	return parts[0], fraction, nil
}

func decimalDigits(text string) bool {
	for index := range text {
		if text[index] < '0' || text[index] > '9' {
			return false
		}
	}
	return true
}

func decimalRatio(numerator, denominator int64) Decimal {
	return Decimal{value: new(big.Rat).SetFrac(big.NewInt(numerator), big.NewInt(denominator))}
}

func (d Decimal) String() string {
	if d.value == nil {
		return "0"
	}
	text := d.value.FloatString(decimalScale)
	text = strings.TrimRight(strings.TrimRight(text, "0"), ".")
	if text == "" {
		return "0"
	}
	return text
}

// Add returns the exact sum of two decimals.
func (d Decimal) Add(other Decimal) Decimal {
	return Decimal{value: new(big.Rat).Add(d.rat(), other.rat())}
}

// Mul returns the exact product of two decimals.
func (d Decimal) Mul(other Decimal) Decimal {
	return Decimal{value: new(big.Rat).Mul(d.rat(), other.rat())}
}

// Div returns the exact quotient of two decimals.
func (d Decimal) Div(other Decimal) (Decimal, error) {
	if other.IsZero() {
		return Decimal{}, ErrZeroDenominator
	}
	return Decimal{value: new(big.Rat).Quo(d.rat(), other.rat())}, nil
}

// IsZero reports whether the decimal has zero value.
func (d Decimal) IsZero() bool { return d.value == nil || d.value.Sign() == 0 }

func (d Decimal) initialized() bool { return d.value != nil }

func (d Decimal) rat() *big.Rat {
	if d.value == nil {
		return new(big.Rat)
	}
	return d.value
}
