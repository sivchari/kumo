package dynamodb

import (
	"net/http"
	"strings"
	"testing"
)

func newKeyedService(t *testing.T) *Service {
	t.Helper()

	svc := newHandlerService(t)
	mustCall(t, svc, "CreateTable", createKeyedTable)
	mustCall(t, svc, "PutItem", `{"TableName":"t","Item":{"pk":{"S":"p"}}}`)

	return svc
}

// A fault of an expression that the request alone shows refuses a transaction
// before its keys and tables are looked at, so nothing is cancelled.
func TestTransactWriteItems_FaultyExpressionRefusedFirst(t *testing.T) {
	t.Parallel()

	svc := newKeyedService(t)

	const (
		wrongKey = `"TableName":"t","Key":{"pk":{"N":"5"}}`
		missing  = `{"Put":{"TableName":"absent","Item":{"pk":{"S":"a"}}}}`
		values   = `,"ExpressionAttributeValues":{":s":{"S":"x"}}`
	)

	for name, actions := range map[string]struct{ body, want string }{
		"a condition and a key of another type": {
			`{"Delete":{` + wrongKey + `,"ConditionExpression":"a = ="}}`, "Invalid ConditionExpression: Syntax error",
		},
		"an update and a key of another type": {
			`{"Update":{` + wrongKey + `,"UpdateExpression":"SET = ="}}`, "Invalid UpdateExpression: Syntax error",
		},
		"an undefined value of an update": {
			`{"Update":{` + wrongKey + `,"UpdateExpression":"SET a = :nope"` + values + `}}`, "attribute value: :nope",
		},
		"a condition after a missing table": {
			missing + `,{"ConditionCheck":{"TableName":"t","Key":{"pk":{"S":"p"}},"ConditionExpression":"a = ="}}`,
			"Invalid ConditionExpression: Syntax error",
		},
	} {
		got := call(t, svc, transactWriteAction, `{"TransactItems":[`+actions.body+`]}`)
		kind, _ := got.body["__type"].(string)

		if got.status != http.StatusBadRequest || !strings.HasSuffix(kind, errCodeValidation) ||
			!strings.Contains(got.message(), actions.want) {
			t.Errorf("%s: answer = %d %v, want %s with %q", name, got.status, got.body, errCodeValidation, actions.want)
		}
	}
}
