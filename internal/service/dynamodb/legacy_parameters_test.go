package dynamodb

import (
	"strings"
	"testing"
)

// callerEntry is what a request holds under a placeholder of its own.
const callerEntry = "mine"

// The placeholders generated for legacy parameters must not replace ones the
// request already has.
func TestApplyLegacyKeyConditions_KeepsCallerPlaceholders(t *testing.T) {
	t.Parallel()

	req := &QueryRequest{
		KeyConditions: map[string]KeyCondition{
			"pk": {ComparisonOperator: "EQ", AttributeValueList: []AttributeValue{{S: new("key")}}},
		},
		ExpressionAttributeNames:  map[string]string{"#kc0": callerEntry},
		ExpressionAttributeValues: map[string]AttributeValue{":kcv0": {S: new(callerEntry)}},
	}

	applyLegacyKeyConditions(req)

	if got := req.ExpressionAttributeNames["#kc0"]; got != callerEntry {
		t.Errorf("caller's #kc0 = %q, want %q", got, callerEntry)
	}

	if got := req.ExpressionAttributeValues[":kcv0"]; got.S == nil || *got.S != callerEntry {
		t.Errorf("caller's :kcv0 was replaced")
	}

	if strings.Contains(req.KeyConditionExpression, "#kc0") || strings.Contains(req.KeyConditionExpression, ":kcv0") {
		t.Errorf("expression %q uses the caller's placeholders", req.KeyConditionExpression)
	}
}

func TestConvertAttributeUpdates_KeepsCallerPlaceholders(t *testing.T) {
	t.Parallel()

	req := &UpdateItemRequest{
		AttributeUpdates: map[string]AttributeValueUpdate{
			"a": {Action: "PUT", Value: AttributeValue{S: new("new")}},
		},
		ExpressionAttributeNames:  map[string]string{"#au0": callerEntry},
		ExpressionAttributeValues: map[string]AttributeValue{":au0": {S: new(callerEntry)}},
	}

	convertAttributeUpdates(req)

	if got := req.ExpressionAttributeNames["#au0"]; got != callerEntry {
		t.Errorf("caller's #au0 = %q, want %q", got, callerEntry)
	}

	if got := req.ExpressionAttributeValues[":au0"]; got.S == nil || *got.S != callerEntry {
		t.Errorf("caller's :au0 was replaced")
	}

	if strings.Contains(req.UpdateExpression, "#au0") || strings.Contains(req.UpdateExpression, ":au0") {
		t.Errorf("expression %q uses the caller's placeholders", req.UpdateExpression)
	}
}
