package dynamodb

import (
	"fmt"
	"net/http"
)

// maxListTablesLimit is the largest Limit of ListTables, and also its default.
const maxListTablesLimit = 100

// requireValidLimit returns the Limit of a list request, or 0 when there is
// none. It writes the validation error and returns false for a Limit below 1 or
// above maxLimit; a maxLimit of 0 means that the operation takes any size.
func requireValidLimit(w http.ResponseWriter, limit *int, maxLimit int) (int, bool) {
	var constraint string

	switch {
	case limit == nil:
		return 0, true
	case *limit < 1:
		constraint = "Member must have value greater than or equal to 1"
	case maxLimit > 0 && *limit > maxLimit:
		constraint = fmt.Sprintf("Member must have value less than or equal to %d", maxLimit)
	default:
		return *limit, true
	}

	writeDynamoDBError(w, errCodeValidation, fmt.Sprintf(validationErrorPrefix+
		"Value '%d' at 'limit' failed to satisfy constraint: %s", *limit, constraint), http.StatusBadRequest)

	return 0, false
}
