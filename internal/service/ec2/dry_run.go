package ec2

import (
	"net/http"
	"strings"
)

const (
	errCodeDryRunOperation = "DryRunOperation"
	msgDryRunOperation     = "Request would have succeeded, but DryRun flag is set."
)

// refuseDryRun answers a request with DryRun set instead of its action, and
// reports whether it did. AWS answers DryRunOperation when the caller may make
// the request, which in kumo every caller may. The request is not validated.
func refuseDryRun(w http.ResponseWriter, r *http.Request) bool {
	if !strings.EqualFold(r.FormValue("DryRun"), "true") {
		return false
	}

	writeError(w, errCodeDryRunOperation, msgDryRunOperation, http.StatusPreconditionFailed)

	return true
}
