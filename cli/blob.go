package cli

import (
	"encoding/base64"
	"fmt"
)

// decodeBlobFlag decodes the value of the binary flag name, which is base64 as
// in AWS CLI v2.
func decodeBlobFlag(name, value string) ([]byte, error) {
	decoded, err := base64.StdEncoding.DecodeString(value)
	if err != nil {
		return nil, fmt.Errorf("--%s takes base64, as in AWS CLI v2: %w", name, err)
	}

	return decoded, nil
}
