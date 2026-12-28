package dynamodb

import (
	"errors"
	"strings"
	"testing"
)

const maxDigits38 = "9.9999999999999999999999999999999999999"

func TestValidateNumber(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "zero with huge exponent", in: "0e1000000000"},
		{name: "largest magnitude", in: maxDigits38 + "E+125"},
		{name: "smallest magnitude, shifted mantissa", in: "0.0001e-126"},
		{name: "only significant digits count", in: "000" + strings.Repeat("0", 50) + "1" + strings.Repeat("0", 60) + "e-40"},
		{name: "overflow", in: "1E+126", want: msgNumberOverflow},
		{name: "exponent beyond int", in: "1e" + strings.Repeat("9", 5000), want: msgNumberOverflow},
		{name: "underflow", in: "9E-131", want: msgNumberUnderflow},
		{name: "39 digits", in: "0.123456789012345678901234567890123456789", want: msgNumberPrecision},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := validateNumber(tt.in)

			var tErr *TableError

			switch {
			case tt.want == "" && err != nil:
				t.Errorf("validateNumber(%.40q) = %v, want nil", tt.in, err)
			case tt.want != "" && (!errors.As(err, &tErr) || tErr.Code != errCodeValidation || tErr.Message != tt.want):
				t.Errorf("validateNumber(%.40q) = %v, want %q", tt.in, err, tt.want)
			}
		})
	}
}

// The one spelling a number is stored and answered in. A number out of range is
// left as written, without being expanded.
func TestCanonicalNumber(t *testing.T) {
	t.Parallel()

	for in, want := range map[string]string{
		"007.50":                                 "7.5",
		"-0.50":                                  "-0.5",
		"1E+2":                                   "100",
		"10e-1":                                  "1",
		"-0":                                     "0",
		"0.0000001e10":                           "1000",
		"12345678901234567890123456789012345678": "12345678901234567890123456789012345678",
		"1e1000000000":                           "1e1000000000",
		"abc":                                    "abc",
	} {
		if got := canonicalNumber(in); got != want {
			t.Errorf("canonicalNumber(%q) = %q, want %q", in, got, want)
		}
	}
}
