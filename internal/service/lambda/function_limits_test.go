package lambda

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

const (
	capacityProvider = `"CapacityProviderArn":"arn:aws:lambda:us-east-1:000000000000:capacity-provider:p"`
	managedProvider  = `"CapacityProviderConfig":{"LambdaManagedInstancesCapacityProviderConfig":{` + capacityProvider + `}}`
)

// CapacityProviderConfig makes a function one of Lambda Managed Instances,
// which has higher limits. Later updates need not repeat it.
func TestHandlers_ManagedInstancesLimits(t *testing.T) {
	t.Parallel()

	svc := newVersionedService(t, NewMemoryStorage(defaultBaseURL))
	create := func(name string) string {
		return fmt.Sprintf(`{"FunctionName":%q,"Role":%q,%s}`, name, testRoleARN, managedProvider)
	}

	expect(t, "create", serve(t, svc.CreateFunction, http.MethodPost, "", create(testFunctionName)), http.StatusCreated)

	rec := serve(t, svc.UpdateFunctionConfiguration, http.MethodPut, configurationPath, `{"MemorySize":32768,"Timeout":5400}`)
	expect(t, "update without CapacityProviderConfig", rec, http.StatusOK)

	over := strings.Replace(create("over"), "{", `{"MemorySize":32769,`, 1)
	expect(t, "create above the limit", serve(t, svc.CreateFunction, http.MethodPost, "", over), http.StatusBadRequest)
}

func TestHandlers_InvalidCapacityProviderConfig(t *testing.T) {
	t.Parallel()

	managed := func(settings string) string {
		return `"CapacityProviderConfig":{"LambdaManagedInstancesCapacityProviderConfig":{` + settings + `}}`
	}

	for _, tt := range []struct{ name, config string }{
		{"not a capacity provider", managed(`"CapacityProviderArn":"arn:aws:lambda:us-east-1:000000000000:function:f"`)},
		{"too much memory", managed(capacityProvider + `,"ExecutionEnvironmentMemoryGiBPerVCpu":8.1`)},
		{"too much concurrency", managed(capacityProvider + `,"PerExecutionEnvironmentMaxConcurrency":1601`)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := newVersionedService(t, newTestStorageWithFunctions(t, testFunctionName))
			body := fmt.Sprintf(`{"FunctionName":"new","Role":%q,%s}`, testRoleARN, tt.config)
			expect(t, "create", serve(t, svc.CreateFunction, http.MethodPost, "", body), http.StatusBadRequest)

			rec := serve(t, svc.UpdateFunctionConfiguration, http.MethodPut, configurationPath, "{"+tt.config+"}")
			expect(t, "update", rec, http.StatusBadRequest)
		})
	}
}

// The limits of a standard function:
// https://docs.aws.amazon.com/lambda/latest/dg/gettingstarted-limits.html
func TestHandlers_FunctionLimits(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, setting string
		refusal       string
	}{
		{"memory below", `"MemorySize":127`, "'MemorySize' value failed to satisfy constraint: Member must have value greater than or equal to 128"},
		{"memory above", `"MemorySize":10241`, "less than or equal to 10240"},
		{"timeout zero", `"Timeout":0`, "'Timeout' value failed to satisfy constraint: Member must have value greater than or equal to 1"},
		{"timeout above", `"Timeout":1801`, "less than or equal to 1800"},
		{"highest", `"MemorySize":10240,"Timeout":1800`, ""},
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
