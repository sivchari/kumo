package lambda

import (
	"cmp"
	"net/http"
	"strings"
)

// kumo publishes no versions and has no aliases, so $LATEST is the only
// Qualifier that names something.

// servesQualifier reports whether the Qualifier parameter of a request names a
// version that exists. It writes ResourceNotFoundException otherwise.
func (s *Service) servesQualifier(w http.ResponseWriter, r *http.Request, functionName string) bool {
	qualifier := r.URL.Query().Get("Qualifier")
	if qualifier == "" || qualifier == latestVersion {
		return true
	}

	target := functionName
	if fn, err := s.storage.GetFunction(r.Context(), functionName); err == nil {
		target = fn.FunctionArn
	}

	writeFunctionError(w, ErrResourceNotFound, "Function not found: "+target+":"+qualifier, http.StatusNotFound)

	return false
}

// policyTarget returns the function a policy request addresses. It writes the
// error response and returns false when the request cannot be served.
func (s *Service) policyTarget(w http.ResponseWriter, r *http.Request) (string, bool) {
	name := extractFunctionNameForListChild(r.URL.Path, "policy")
	if name == "" {
		writeFunctionError(w, ErrInvalidParameterValue, "FunctionName is required", http.StatusBadRequest)

		return "", false
	}

	return name, s.servesQualifier(w, r, name)
}

// permissionTarget is policyTarget for AddPermission, which also refuses
// $LATEST: Lambda adds no policy to that version.
func (s *Service) permissionTarget(w http.ResponseWriter, r *http.Request) (string, bool) {
	name, ok := s.policyTarget(w, r)
	if !ok {
		return "", false
	}

	if r.URL.Query().Get("Qualifier") == latestVersion || qualifierInName(name) == latestVersion {
		writeFunctionError(w, ErrInvalidParameterValue,
			"We currently do not support adding policies for $LATEST.", http.StatusBadRequest)

		return "", false
	}

	return name, true
}

// qualifierInName returns the qualifier that is part of a FunctionName, if any.
func qualifierInName(functionName string) string {
	m := functionNamePattern.FindStringSubmatch(functionName)
	if m == nil {
		return ""
	}

	return m[functionNamePattern.SubexpIndex("qualifier")]
}

// removesFunction reports whether a DeleteFunction request removes the function,
// which only an unqualified one does. It answers a qualified request itself:
// $LATEST and aliases cannot be deleted this way, and deleting a version that
// does not exist succeeds.
func (s *Service) removesFunction(w http.ResponseWriter, r *http.Request, functionName string) bool {
	inName := qualifierInName(functionName)

	switch qualifier := cmp.Or(r.URL.Query().Get("Qualifier"), inName); {
	case qualifier == "":
		return true
	case qualifier == latestVersion:
		writeFunctionError(w, ErrInvalidParameterValue,
			"$LATEST version cannot be deleted without deleting the function.", http.StatusBadRequest)
	case !isVersionNumber(qualifier):
		writeFunctionError(w, ErrInvalidParameterValue,
			"Deletion of aliases is not currently supported.", http.StatusBadRequest)
	default:
		unqualified := strings.TrimSuffix(functionName, ":"+inName)
		if _, err := s.storage.GetFunction(r.Context(), unqualified); err != nil {
			handleGetFunctionError(w, err)

			return false
		}

		w.WriteHeader(http.StatusNoContent)
	}

	return false
}

// isVersionNumber reports whether a qualifier is a published version number
// rather than an alias, which cannot be all digits.
func isVersionNumber(qualifier string) bool {
	return strings.Trim(qualifier, "0123456789") == ""
}
