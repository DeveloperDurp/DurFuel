package domain

import (
	"slices"
	"strings"
)

type (
	// RawCurrency is untrusted ISO currency input.
	RawCurrency string
	// Currency is an ISO 4217 currency code.
	Currency struct{ code string }
	// Money is a non-negative amount with its currency attached.
	Money struct {
		amount   Decimal
		currency Currency
	}
)

var supportedISO4217Currencies = [...]string{
	"AUD", "CAD", "CHF", "CNY", "EUR", "GBP", "HKD", "INR",
	"JPY", "KRW", "NOK", "NZD", "SEK", "SGD", "USD", "ZAR",
}

// NewCurrency parses an ISO 4217 currency code.
func NewCurrency(raw RawCurrency) (Currency, error) {
	code := strings.TrimSpace(string(raw))
	if !slices.Contains(supportedISO4217Currencies[:], code) {
		return Currency{}, fieldError("currency", ErrInvalidCurrency)
	}
	return Currency{code: code}, nil
}

// NewMoney parses an amount for a previously parsed currency.
func NewMoney(raw RawDecimal, currency Currency) (Money, error) {
	amount, err := NewDecimal(raw)
	if err != nil {
		return Money{}, err
	}
	if currency.code == "" {
		return Money{}, ErrInvalidCurrency
	}
	return Money{amount: amount, currency: currency}, nil
}

func (c Currency) String() string { return c.code }
func (m Money) String() string    { return m.amount.String() + " " + m.currency.String() }

// Currency returns the amount's currency.
func (m Money) Currency() Currency { return m.currency }

// Amount returns the exact amount in the original currency.
func (m Money) Amount() Decimal { return m.amount }

// Mul scales the amount without rounding or changing currency.
func (m Money) Mul(quantity Decimal) Money {
	return Money{amount: m.amount.Mul(quantity), currency: m.currency}
}
