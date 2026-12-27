package ec2

import (
	"fmt"
	"net/http"
	"strconv"
)

const (
	errCodeDryRunOperation = "DryRunOperation"
	msgDryRunOperation     = "Request would have succeeded, but DryRun flag is set."
)

// refuseDryRun answers a request with DryRun set instead of its action, and
// reports whether it did. AWS answers DryRunOperation when the caller may make
// the request, which in kumo every caller may. The request is not validated.
// A DryRun value that is not a boolean is refused too: running the action could
// change what the caller meant to keep.
func refuseDryRun(w http.ResponseWriter, r *http.Request) bool {
	value := r.FormValue("DryRun")
	if value == "" {
		return false
	}

	dryRun, err := strconv.ParseBool(value)

	switch {
	case err != nil:
		writeError(w, errInvalidParameter,
			fmt.Sprintf("Invalid value '%s' for DryRun. Expecting 'true' or 'false'.", value), http.StatusBadRequest)
	case dryRun:
		writeError(w, errCodeDryRunOperation, msgDryRunOperation, http.StatusPreconditionFailed)
	default:
		return false
	}

	return true
}
