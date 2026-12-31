package cash

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	apperrors "rdmm404/voltr-finance/internal/app/errors"
)

// Ten whole digits and two decimals is what numeric(12,2) holds.
var moneyPattern = regexp.MustCompile(`^-?[0-9]{1,10}(\.[0-9]{1,2})?$`)

func parseMoney(field, value string) (int64, error) {
	if !moneyPattern.MatchString(value) {
		return 0, apperrors.Validation(fmt.Sprintf("%s must be a number like 1234.56, without $ or commas; got %q", field, value))
	}
	whole, fraction, _ := strings.Cut(value, ".")
	cents, err := strconv.ParseInt(whole+(fraction + "00")[:2], 10, 64)
	if err != nil {
		return 0, apperrors.Internal(err)
	}
	return cents, nil
}

// optionalCents reads an amount that may be left out.
func optionalCents(field string, value *string) (*int64, error) {
	if value == nil {
		return nil, nil
	}
	cents, err := parseMoney(field, *value)
	return &cents, err
}

func money(cents int64) string {
	sign := ""
	if cents < 0 {
		sign, cents = "-", -cents
	}
	return fmt.Sprintf("%s%d.%02d", sign, cents/100, cents%100)
}
