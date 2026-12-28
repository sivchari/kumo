package dynamodb

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The actions that tables of test cases name.
const (
	queryAction         = "Query"
	scanAction          = "Scan"
	putItemAction       = "PutItem"
	updateItemAction    = "UpdateItem"
	deleteItemAction    = "DeleteItem"
	batchWriteAction    = "BatchWriteItem"
	transactWriteAction = "TransactWriteItems"
	getItemAction       = "GetItem"

	describeBackupsAction = "DescribeContinuousBackups"
)

// answer is what an action answered.
type answer struct {
	status int
	body   map[string]any
}

// message returns the message of a refusal, or "" for a success.
func (a answer) message() string {
	message, _ := a.body["message"].(string)

	return message
}

// call sends body to action of svc.
func call(t *testing.T, svc *Service, action, body string) answer {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(body))
	req.Header.Set("X-Amz-Target", "DynamoDB_20120810."+action)

	w := httptest.NewRecorder()
	svc.DispatchAction(w, req)

	decoded := answer{status: w.Code}
	if err := json.Unmarshal(w.Body.Bytes(), &decoded.body); err != nil {
		t.Fatalf("%s: decode %q: %v", action, w.Body.String(), err)
	}

	return decoded
}

// mustCall sends body to action of svc and fails the test if it is refused.
func mustCall(t *testing.T, svc *Service, action, body string) answer {
	t.Helper()

	got := call(t, svc, action, body)
	if got.status != http.StatusOK {
		t.Fatalf("%s %s: status %d: %v", action, body, got.status, got.body)
	}

	return got
}

// assertRefusal fails the test unless got is a ValidationException with message.
func assertRefusal(t *testing.T, got answer, message string) {
	t.Helper()

	kind, _ := got.body["__type"].(string)
	if got.status != http.StatusBadRequest || !strings.HasSuffix(kind, errCodeValidation) || got.message() != message {
		t.Errorf("answer = %d %v, want %s %q", got.status, got.body, errCodeValidation, message)
	}
}

// newHandlerService returns a service over an empty storage.
func newHandlerService(t *testing.T) *Service {
	t.Helper()

	return New(newTestStorage(t))
}
