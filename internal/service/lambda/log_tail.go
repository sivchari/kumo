package lambda

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"time"
)

const (
	headerLogType   = "X-Amz-Log-Type"
	headerLogResult = "X-Amz-Log-Result"

	logTypeNone = "None"
	logTypeTail = "Tail"
)

// checkLogType reports whether the LogType of an Invoke request is one Lambda
// knows. It writes the error response when it is not.
func checkLogType(w http.ResponseWriter, r *http.Request) bool {
	switch logType := r.Header.Get(headerLogType); logType {
	case "", logTypeNone, logTypeTail:
		return true
	default:
		writeFunctionError(w, ErrInvalidParameterValue, fmt.Sprintf(
			"1 validation error detected: Value '%s' at 'logType' failed to satisfy constraint: "+
				"Member must satisfy enum value set: [None, Tail]", logType), http.StatusBadRequest)

		return false
	}
}

// setLogTail sets the log tail of one synchronous invocation: the lines Lambda
// itself logs about it. kumo does not see what a function writes, so that is not
// among them, and neither is the memory it used.
func setLogTail(w http.ResponseWriter, target *Function, requestID string, duration time.Duration) {
	billed := (duration + time.Millisecond - 1) / time.Millisecond
	tail := fmt.Sprintf("START RequestId: %s Version: %s\n"+
		"END RequestId: %s\n"+
		"REPORT RequestId: %s\tDuration: %.2f ms\tBilled Duration: %d ms\tMemory Size: %d MB\t\n",
		requestID, target.Version,
		requestID,
		requestID, float64(duration)/float64(time.Millisecond), int64(billed), target.MemorySize)

	w.Header().Set(headerLogResult, base64.StdEncoding.EncodeToString([]byte(tail)))
}
