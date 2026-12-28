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

	const provider = managedProvider

	for _, tt := range []struct {
		name, settings string
		accepted       bool
	}{
		{"highest", provider + `,"MemorySize":32768,"Timeout":5400`, true},
		{"memory above", provider + `,"MemorySize":32769`, false},
		{"timeout above", provider + `,"Timeout":5401`, false},
		{"null provider", `"CapacityProviderConfig":null,"MemorySize":32768`, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := newVersionedService(t, newTestStorageWithFunctions(t, testFunctionName))
			created, updated := http.StatusCreated, http.StatusOK

			if !tt.accepted {
				created, updated = http.StatusBadRequest, http.StatusBadRequest
			}

			body := fmt.Sprintf(`{"FunctionName":"new","Role":%q,%s}`, testRoleARN, tt.settings)
			rec := serve(t, svc.CreateFunction, http.MethodPost, "", body)
			expect(t, "create", rec, created)

			rec = serve(t, svc.UpdateFunctionConfiguration, http.MethodPut, configurationPath, "{"+tt.settings+"}")
			expect(t, "update a standard function", rec, updated)
		})
	}
}

func TestHandlers_ManagedInstancesUpdate(t *testing.T) {
	t.Parallel()

	svc := newVersionedService(t, NewMemoryStorage(defaultBaseURL))

	body := fmt.Sprintf(`{"FunctionName":%q,"Role":%q,%s}`, testFunctionName, testRoleARN, managedProvider)
	expect(t, "create", serve(t, svc.CreateFunction, http.MethodPost, "", body), http.StatusCreated)

	rec := serve(t, svc.UpdateFunctionConfiguration, http.MethodPut, configurationPath, `{"MemorySize":32768,"Timeout":5400}`)
	expect(t, "update without CapacityProviderConfig", rec, http.StatusOK)
}

// expectProvider reports a response whose configuration is not want.
func expectProvider(t *testing.T, step string, got map[string]any, want string) {
	t.Helper()

	expectSettings(t, step, got, "{"+want+"}")
}

func TestHandlers_CapacityProviderConfig(t *testing.T) {
	t.Parallel()

	const sized = `"CapacityProviderConfig":{"LambdaManagedInstancesCapacityProviderConfig":{` + capacityProvider +
		`,"ExecutionEnvironmentMemoryGiBPerVCpu":8,"PerExecutionEnvironmentMaxConcurrency":1600}}`

	svc := newVersionedService(t, NewMemoryStorage(defaultBaseURL))
	call := func(handler http.HandlerFunc, method, path, body string, status int) map[string]any {
		rec := serve(t, handler, method, path, body)
		expect(t, method+" "+path, rec, status)

		return jsonObject(t, rec.Body.Bytes())
	}

	body := fmt.Sprintf(`{"FunctionName":%q,"Role":%q,%s}`, testFunctionName, testRoleARN, managedProvider)
	expectProvider(t, "create", call(svc.CreateFunction, http.MethodPost, "", body, http.StatusCreated), managedProvider)

	first := call(svc.PublishVersion, http.MethodPost, testFunctionName+"/versions", "", http.StatusCreated)
	expectProvider(t, "publish", first, managedProvider)

	updated := call(svc.UpdateFunctionConfiguration, http.MethodPut, configurationPath, "{"+sized+"}", http.StatusOK)
	expectProvider(t, "update", updated, sized)

	got := call(svc.GetFunctionConfiguration, http.MethodGet, configurationPath, "", http.StatusOK)
	expectProvider(t, "get", got, sized)

	// A change of the capacity provider settings alone makes a new version, and
	// the earlier one keeps its own.
	second := call(svc.PublishVersion, http.MethodPost, testFunctionName+"/versions", "", http.StatusCreated)
	expectSettings(t, "publish again", second, `{"Version": "2"}`)
	expectProvider(t, "publish again", second, sized)

	old := call(svc.GetFunctionConfiguration, http.MethodGet, configurationPath+"?Qualifier=1", "", http.StatusOK)
	expectProvider(t, "version 1", old, managedProvider)
}

func TestHandlers_InvalidCapacityProviderConfig(t *testing.T) {
	t.Parallel()

	managed := func(settings string) string {
		return `"CapacityProviderConfig":{"LambdaManagedInstancesCapacityProviderConfig":{` + settings + `}}`
	}
	long := `"CapacityProviderArn":"arn:aws:lambda:us-east-1:000000000000:capacity-provider:` + strings.Repeat("p", maxCapacityProviderARNLength) + `"`

	for _, tt := range []struct{ name, config string }{
		{"empty", `"CapacityProviderConfig":{}`},
		{"no ARN", managed("")},
		{"not a capacity provider", managed(`"CapacityProviderArn":"arn:aws:lambda:us-east-1:000000000000:function:f"`)},
		{"ARN too long", managed(long)},
		{"too little memory", managed(capacityProvider + `,"ExecutionEnvironmentMemoryGiBPerVCpu":1.9`)},
		{"too much memory", managed(capacityProvider + `,"ExecutionEnvironmentMemoryGiBPerVCpu":8.1`)},
		{"no concurrency", managed(capacityProvider + `,"PerExecutionEnvironmentMaxConcurrency":0`)},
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
