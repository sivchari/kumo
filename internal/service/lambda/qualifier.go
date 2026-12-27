package lambda

import (
	"cmp"
	"net/http"
	"strings"
)

// qualifiedName returns the FunctionName of a request with its Qualifier
// parameter as part of it. It writes InvalidParameterValueException when the
// name already carries a different one.
func qualifiedName(w http.ResponseWriter, r *http.Request, functionName string) (string, bool) {
	qualifier := r.URL.Query().Get("Qualifier")
	if qualifier == "" {
		return functionName, true
	}

	switch qualifierInName(functionName) {
	case "":
		return functionName + ":" + qualifier, true
	case qualifier:
		return functionName, true
	}

	writeFunctionError(w, ErrInvalidParameterValue,
		"The derived qualifier from the function name does not match the specified qualifier.", http.StatusBadRequest)

	return "", false
}

// policyTarget returns the function, version or alias a policy request
// addresses. It writes the error response and returns false when the request
// cannot be served.
func (s *Service) policyTarget(w http.ResponseWriter, r *http.Request) (string, bool) {
	name := extractFunctionNameForListChild(r.URL.Path, "policy")
	if name == "" {
		writeFunctionError(w, ErrInvalidParameterValue, "FunctionName is required", http.StatusBadRequest)

		return "", false
	}

	return qualifiedName(w, r, name)
}

// permissionTarget is policyTarget for AddPermission, which also refuses
// $LATEST: Lambda adds no policy to that version.
func (s *Service) permissionTarget(w http.ResponseWriter, r *http.Request) (string, bool) {
	name, ok := s.policyTarget(w, r)
	if !ok {
		return "", false
	}

	if qualifierInName(name) == latestVersion {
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
	if _, ok := qualifiedName(w, r, functionName); !ok {
		return false
	}

	unqualified, inName := splitQualifiedName(functionName)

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
		if err := s.storage.DeleteVersion(r.Context(), unqualified, qualifier); err != nil {
			handleFunctionError(w, err)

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
