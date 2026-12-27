package lambda

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// The limits of a standard function:
// https://docs.aws.amazon.com/lambda/latest/dg/gettingstarted-limits.html
func TestHandlers_FunctionLimits(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, setting string
		refusal       string
	}{
		{"memory below", `"MemorySize":127`, "'MemorySize' value failed to satisfy constraint: Member must have value greater than or equal to 128"},
		{"memory zero", `"MemorySize":0`, "greater than or equal to 128"},
		{"memory lowest", `"MemorySize":128`, ""},
		{"memory highest", `"MemorySize":10240`, ""},
		{"memory above", `"MemorySize":10241`, "less than or equal to 10240"},
		{"timeout negative", `"Timeout":-1`, "'Timeout' value failed to satisfy constraint: Member must have value greater than or equal to 1"},
		{"timeout zero", `"Timeout":0`, "greater than or equal to 1"},
		{"timeout lowest", `"Timeout":1`, ""},
		{"timeout above fifteen minutes", `"Timeout":901`, ""},
		{"timeout highest", `"Timeout":1800`, ""},
		{"timeout above", `"Timeout":1801`, "less than or equal to 1800"},
		{"neither", `"MemorySize":null`, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := newTestStorageWithFunctions(t, testFunctionName)
			svc := newVersionedService(t, s)
			created, updated := http.StatusCreated, http.StatusOK

			if tt.refusal != "" {
				created, updated = http.StatusBadRequest, http.StatusBadRequest
			}

			body := fmt.Sprintf(`{"FunctionName":"new","Role":%q,%s}`, testRoleARN, tt.setting)
			rec := serve(t, svc.CreateFunction, http.MethodPost, "", body)
			expect(t, "create", rec, created)

			if !strings.Contains(rec.Body.String(), tt.refusal) {
				t.Errorf("create: %s, want %q", rec.Body, tt.refusal)
			}

			before := getFunction(t, s, testFunctionName)
			rec = serve(t, svc.UpdateFunctionConfiguration, http.MethodPut, configurationPath, "{"+tt.setting+"}")
			expect(t, "update", rec, updated)

			if after := getFunction(t, s, testFunctionName); tt.refusal != "" && after.RevisionID != before.RevisionID {
				t.Errorf("a refused update changed the function: %d MB, %d s", after.MemorySize, after.Timeout)
			}
		})
	}
}
