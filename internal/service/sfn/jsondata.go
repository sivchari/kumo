package sfn

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
)

// numberPrecision is enough bits to compare any integer of up to 60 digits
// exactly.
const numberPrecision = 200

// decodeJSON is json.Unmarshal with numbers kept as written: as float64 a large
// integer would change on its way through a state.
func decodeJSON(data []byte, v any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()

	if err := decoder.Decode(v); err != nil {
		return fmt.Errorf("decode JSON: %w", err)
	}

	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return errors.New("decode JSON: data after the top-level value")
	}

	return nil
}

// numberLiteral is a number operand of a definition. json.Number would also
// accept a number written as a string.
type numberLiteral string

// UnmarshalJSON keeps the digits of a JSON number and refuses other values.
func (n *numberLiteral) UnmarshalJSON(data []byte) error {
	var number float64
	if err := json.Unmarshal(data, &number); err != nil {
		return fmt.Errorf("number operand: %w", err)
	}

	*n = numberLiteral(data)

	return nil
}

// asNumber returns value, if it is a number.
func asNumber(value any) (*big.Float, bool) {
	switch v := value.(type) {
	case json.Number:
		n, _, err := big.ParseFloat(v.String(), 10, numberPrecision, big.ToNearestEven)

		return n, err == nil
	case float64:
		return big.NewFloat(v).SetPrec(numberPrecision), true
	case int:
		return new(big.Float).SetPrec(numberPrecision).SetInt64(int64(v)), true
	default:
		return nil, false
	}
}
