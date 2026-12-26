package eventbridge

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestListOperations_DefaultPageSize checks that a list without a Limit answers
// 100 items and the token of the rest.
func TestListOperations_DefaultPageSize(t *testing.T) {
	t.Parallel()

	svc := New(NewMemoryStorage())
	createPagedResources(t, svc.storage, maxPageLimit+1)

	for _, tt := range []struct {
		action, body, field string
		want                int
	}{
		// The default bus is listed too.
		{action: "ListEventBuses", body: `{}`, field: "EventBuses", want: 100},
		{action: "ListRules", body: `{}`, field: "Rules", want: 100},
		{action: "ListTargetsByRule", body: `{"Rule":"rule-0"}`, field: "Targets", want: 100},
	} {
		t.Run(tt.action, func(t *testing.T) {
			t.Parallel()

			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(tt.body))
			req.Header.Set("X-Amz-Target", svc.TargetPrefix()+"."+tt.action)

			rec := httptest.NewRecorder()
			svc.DispatchAction(rec, req)

			var resp map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
				t.Fatal(err)
			}

			items, ok := resp[tt.field].([]any)
			if !ok {
				t.Fatalf("no %s in %s", tt.field, rec.Body)
			}

			if len(items) != tt.want {
				t.Errorf("got %d items, want %d", len(items), tt.want)
			}

			if token, _ := resp["NextToken"].(string); token == "" {
				t.Error("got no NextToken")
			}
		})
	}
}

// createPagedResources creates count event buses, count rules on the default
// bus and count targets of the rule "rule-0".
func createPagedResources(t *testing.T, storage Storage, count int) {
	t.Helper()

	for i := range count {
		if _, err := storage.CreateEventBus(t.Context(), &CreateEventBusRequest{
			Name: fmt.Sprintf("bus-%d", i),
		}); err != nil {
			t.Fatal(err)
		}

		if _, err := storage.PutRule(t.Context(), &PutRuleRequest{
			Name: fmt.Sprintf("rule-%d", i), EventPattern: `{"source":["paging"]}`,
		}); err != nil {
			t.Fatal(err)
		}

		if _, err := storage.PutTargets(t.Context(), "", "rule-0", []TargetInput{{
			ID: fmt.Sprintf("target-%d", i), Arn: "arn:aws:sqs:us-east-1:000000000000:paging",
		}}); err != nil {
			t.Fatal(err)
		}
	}
}
