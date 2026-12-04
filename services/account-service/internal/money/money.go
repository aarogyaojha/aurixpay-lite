// Package money provides exact minor-unit (paisa) parsing and formatting for NPR amounts
// without ever using floating-point arithmetic.
package money

import (
	"errors"
	"fmt"
	"strings"
)

const (
	// PaisaPerNPR is the number of minor units (paisa) in 1 NPR.
	PaisaPerNPR int64 = 100

	// MaxTransferPaisa caps a single transfer at 1,000,000.00 NPR.
	MaxTransferPaisa int64 = 1_000_000 * PaisaPerNPR

	// maxDBIntegerDigits matches NUMERIC(14, 2) which holds up to 12 integer digits.
	maxDBIntegerDigits = 12
)

var (
	// ErrInvalidAmount indicates an amount string violated syntax or precision rules.
	ErrInvalidAmount = errors.New("amount must be a positive number with at most 2 decimal places")

	// ErrAmountNotPositive indicates a transfer amount was zero.
	ErrAmountNotPositive = errors.New("amount must be greater than zero")

	// ErrAmountTooLarge indicates a transfer amount exceeded MaxTransferPaisa.
	ErrAmountTooLarge = errors.New("amount exceeds maximum allowed transfer of 1000000.00 NPR")
)

// ParseTransferAmount strictly parses a decimal NPR string into int64 paisa.
// It rejects signs, whitespace, exponent notation, more than 2 decimal places,
// non-positive values, and amounts above 1,000,000.00 NPR.
func ParseTransferAmount(raw string) (int64, error) {
	paisa, err := parseStrictDecimal(raw)
	if err != nil {
		return 0, err
	}
	if paisa <= 0 {
		return 0, ErrAmountNotPositive
	}
	if paisa > MaxTransferPaisa {
		return 0, ErrAmountTooLarge
	}
	return paisa, nil
}

// ParseDBAmount parses a non-negative NUMERIC(14,2) string from PostgreSQL into int64 paisa.
func ParseDBAmount(raw string) (int64, error) {
	return parseStrictDecimal(raw)
}

// FormatPaisa formats minor units (paisa) as a fixed 2-decimal NPR string.
func FormatPaisa(paisa int64) string {
	sign := ""
	if paisa < 0 {
		sign = "-"
		paisa = -paisa
	}
	major := paisa / PaisaPerNPR
	minor := paisa % PaisaPerNPR
	return fmt.Sprintf("%s%d.%02d", sign, major, minor)
}

func parseStrictDecimal(raw string) (int64, error) {
	if raw == "" {
		return 0, ErrInvalidAmount
	}

	dotCount := 0
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if c == '.' {
			dotCount++
			if dotCount > 1 {
				return 0, ErrInvalidAmount
			}
			continue
		}
		// Reject signs, whitespace, exponents, commas, and all non-ASCII-digit bytes.
		if c < '0' || c > '9' {
			return 0, ErrInvalidAmount
		}
	}

	intPart := raw
	fracPart := ""
	if dotIdx := strings.IndexByte(raw, '.'); dotIdx >= 0 {
		intPart = raw[:dotIdx]
		fracPart = raw[dotIdx+1:]
		if len(intPart) == 0 || len(fracPart) == 0 || len(fracPart) > 2 {
			return 0, ErrInvalidAmount
		}
	}

	if len(intPart) == 0 || len(intPart) > maxDBIntegerDigits {
		return 0, ErrInvalidAmount
	}
	// Reject leading zeros such as "007.50" or "00.50", allowing only a single "0".
	if len(intPart) > 1 && intPart[0] == '0' {
		return 0, ErrInvalidAmount
	}

	var major int64
	for i := 0; i < len(intPart); i++ {
		major = major*10 + int64(intPart[i]-'0')
	}

	var minor int64
	switch len(fracPart) {
	case 0:
		minor = 0
	case 1:
		minor = int64(fracPart[0]-'0') * 10
	case 2:
		minor = int64(fracPart[0]-'0')*10 + int64(fracPart[1]-'0')
	}

	return major*PaisaPerNPR + minor, nil
}
