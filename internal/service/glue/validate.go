package glue

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	// maxNameLength is the longest name of a Glue resource.
	maxNameLength = 255

	// maxTags is the most tags a resource, or one request, can have.
	maxTags = 50
)

// invalidInput returns the refusal of a request that asks for something wrong.
func invalidInput(format string, args ...any) error {
	return &Error{Code: errInvalidInput, Message: fmt.Sprintf(format, args...)}
}

// notFound returns the refusal of a request for what does not exist.
func notFound(format string, args ...any) error {
	return &Error{Code: errEntityNotFound, Message: fmt.Sprintf(format, args...)}
}

// validateName checks the name of a resource of that kind: one line of 1 to 255
// characters, which may hold tabs but no other control characters.
func validateName(kind, name string) error {
	if name == "" {
		return invalidInput("%s name is required", kind)
	}

	if utf8.RuneCountInString(name) > maxNameLength {
		return invalidInput("%s name is longer than %d characters", kind, maxNameLength)
	}

	if strings.ContainsFunc(name, func(r rune) bool { return r < ' ' && r != '\t' }) {
		return invalidInput("%s name %q holds a control character", kind, name)
	}

	return nil
}
