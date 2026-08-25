package domain

import "strings"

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
	if len(code) != 3 || !isISOCurrency(code) {
		return Currency{}, fieldError("currency", ErrInvalidCurrency, string(raw))
	}
	return Currency{code: code}, nil
}

func isISOCurrency(code string) bool {
	for _, supported := range supportedISO4217Currencies {
		if code == supported {
			return true
		}
	}
	return false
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
