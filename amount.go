package sepaxml

import "strconv"

const (
	// MinAmountCents is the smallest positive transaction amount.
	MinAmountCents = 1
	// MaxAmountCents is the largest supported transaction amount, in cents.
	MaxAmountCents = 99_999_999_999
	// MaxControlSumCents is the largest supported aggregate amount, in cents.
	MaxControlSumCents = 999_999_999_999_999_999
)

// FormatAmount converts cents to a decimal with two fractional digits (PHP: amount formatting).
// For example, FormatAmount(12345) returns "123.45".
func FormatAmount(cents int64) (string, error) {
	if cents < 0 || cents > MaxControlSumCents {
		return "", problem(ErrInvalidAmount, "Amount", "must be within the supported control sum range")
	}
	return formatCents(cents), nil
}

func formatCents(cents int64) string {
	fraction := cents % 100
	return strconv.FormatInt(cents/100, 10) + "." + string([]byte{byte('0' + fraction/10), byte('0' + fraction%10)})
}

// ValidateTransactionAmount checks the supported positive transaction amount range.
func ValidateTransactionAmount(cents int64) error {
	if cents < MinAmountCents || cents > MaxAmountCents {
		return problem(ErrInvalidAmount, "Amount", "must be within the positive transaction range")
	}
	return nil
}

func addCents(total, cents int64) (int64, *Error) {
	if cents < 0 || cents > MaxControlSumCents-total {
		return 0, problem(ErrInvalidAmount, "CtrlSum", "exceeds the supported control sum range")
	}
	return total + cents, nil
}
