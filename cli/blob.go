package cli

import (
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/pflag"
)

// The values of --cli-binary-format, as in AWS CLI v2.
const (
	binaryFormatBase64 binaryFormat = "base64"
	binaryFormatRaw    binaryFormat = "raw-in-base64-out"
)

// errFileValue refuses the prefixes with which AWS CLI v2 reads a value from a
// file.
var errFileValue = errors.New("kumo's CLI does not read file:// or fileb:// values; give the value itself")

// binaryFormat is the value of --cli-binary-format: how the text given for a
// binary value is read.
type binaryFormat string

// String returns the value of the flag.
func (f *binaryFormat) String() string { return string(*f) }

// Set sets the flag, refusing a value AWS CLI v2 does not have.
func (f *binaryFormat) Set(value string) error {
	if format := binaryFormat(value); format == binaryFormatBase64 || format == binaryFormatRaw {
		*f = format

		return nil
	}

	return fmt.Errorf("must be %s or %s", binaryFormatBase64, binaryFormatRaw)
}

// Type names the kind of value in the help text.
func (f *binaryFormat) Type() string { return "format" }

// addBinaryFormatFlag adds --cli-binary-format to flags with its default.
func addBinaryFormatFlag(flags *pflag.FlagSet) {
	cliBinaryFormat = binaryFormatBase64
	flags.Var(&cliBinaryFormat, "cli-binary-format", "How binary values are given: base64 or raw-in-base64-out")
}

// decodeBlob returns the bytes that value stands for under --cli-binary-format.
func decodeBlob(value string) ([]byte, error) {
	// AWS CLI v2 never sends such a value as it is, so neither does kumo.
	if strings.HasPrefix(value, "file://") || strings.HasPrefix(value, "fileb://") {
		return nil, errFileValue
	}

	if cliBinaryFormat == binaryFormatRaw {
		return []byte(value), nil
	}

	decoded, err := base64.StdEncoding.DecodeString(value)
	if err != nil {
		return nil, fmt.Errorf("a binary value is base64 unless --cli-binary-format is %s: %w", binaryFormatRaw, err)
	}

	return decoded, nil
}

// decodeBlobFlag is decodeBlob for the value of the flag name.
func decodeBlobFlag(name, value string) ([]byte, error) {
	decoded, err := decodeBlob(value)
	if err != nil {
		return nil, fmt.Errorf("decode --%s: %w", name, err)
	}

	return decoded, nil
}
