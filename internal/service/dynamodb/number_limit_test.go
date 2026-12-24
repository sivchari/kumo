package dynamodb

import (
	"errors"
	"testing"
)

func TestApplyUpdateExpression_ArithmeticLimits(t *testing.T) {
	t.Parallel()

	const (
		largest = "9.9999999999999999999999999999999999999E+125"
		// The smallest magnitude, spelled with a trailing zero.
		smallest = "1.0E-130"
		add      = "ADD n :v"
		subtract = "SET n = n - :v"
	)

	tests := []struct {
		name          string
		stored, value string
		expr          string
		want          string
		wantMessage   string
	}{
		{name: "add keeps 38 digits", stored: "1E+37", value: "1", expr: add, want: "10000000000000000000000000000000000001"},
		{name: "add needs 39 digits", stored: "1E+38", value: "1", expr: add, wantMessage: msgNumberPrecision},
		{name: "set needs 126 digits", stored: "1E+125", value: "1", expr: "SET n = n + :v", wantMessage: msgNumberPrecision},
		{name: "add overflows", stored: largest, value: largest, expr: add, wantMessage: msgNumberOverflow},
		{name: "set overflows", stored: largest, value: "-" + largest, expr: subtract, wantMessage: msgNumberOverflow},
		{name: "set underflows", stored: "1.5E-130", value: smallest, expr: subtract, wantMessage: msgNumberUnderflow},
		{name: "set cancels to zero", stored: smallest, value: smallest, expr: subtract, want: "0"},
	}

	s := &MemoryStorage{}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			item := Item{"n": {N: &tt.stored}}
			got, err := s.applyUpdateExpression(item, tt.expr, nil, map[string]AttributeValue{":v": {N: &tt.value}})

			if tt.wantMessage != "" {
				var tableErr *TableError
				if !errors.As(err, &tableErr) || tableErr.Code != errCodeValidation || tableErr.Message != tt.wantMessage {
					t.Fatalf("error = %v, want a ValidationException %q", err, tt.wantMessage)
				}

				return
			}

			if err != nil {
				t.Fatalf("applyUpdateExpression() error = %v", err)
			}

			if *got["n"].N != tt.want {
				t.Errorf("n = %s, want %s", *got["n"].N, tt.want)
			}
		})
	}
}
