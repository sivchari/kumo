package iam

import (
	"net/http"
	"strings"
)

// requestUserName returns the user a request is about: its UserName, or else
// the user whose access key signed it, as IAM does for the operations that may
// leave UserName out. Signatures are not verified, and there is no root user to
// stand for any other key.
func (s *Service) requestUserName(r *http.Request) (string, *Error) {
	if userName := getFormValue(r, "UserName"); userName != "" {
		return userName, nil
	}

	_, credential, _ := strings.Cut(r.Header.Get("Authorization"), "Credential=")
	accessKeyID, _, _ := strings.Cut(credential, "/")

	owner, _, err := s.storage.GetAccessKeyLastUsed(r.Context(), accessKeyID)
	if err != nil {
		return "", &Error{Code: errValidation, Message: "Must specify userName when calling with non-User credentials"}
	}

	return owner, nil
}
