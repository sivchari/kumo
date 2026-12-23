//go:build integration

package integration

import (
	"errors"
	"strings"

	"github.com/aws/smithy-go"
)

// normalizeToken replaces a value that differs between runs in the message of
// an API error, so that goldens can record the message.
func normalizeToken(err error, value string) error {
	return rewriteMessage(err, func(message string) string {
		return strings.ReplaceAll(message, value, "*")
	})
}

// normalizeCooldown drops the time a cooldown ends from its message.
func normalizeCooldown(err error) error {
	return rewriteMessage(err, func(message string) string {
		before, _, _ := strings.Cut(message, " until ")

		return before
	})
}

func rewriteMessage(err error, rewrite func(string) string) error {
	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) {
		return err
	}

	return &smithy.GenericAPIError{Code: apiErr.ErrorCode(), Message: rewrite(apiErr.ErrorMessage())}
}
