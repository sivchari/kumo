package lambda

import (
	"net/http"
	"testing"
)

func TestUpdateFunctionConfiguration_Description(t *testing.T) {
	t.Parallel()

	const first = "first"

	for _, tt := range []struct{ name, body, want string }{
		{"absent", `{}`, first},
		{"null", `{"Description":null}`, first},
		{"empty", `{"Description":""}`, ""},
		{"replaced", `{"Description":"second"}`, "second"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := newTestStorageWithFunctions(t, testFunctionName)
			svc := newVersionedService(t, s)

			for _, body := range []string{`{"Description":"` + first + `"}`, tt.body} {
				rec := serve(t, svc.UpdateFunctionConfiguration, http.MethodPut, configurationPath, body)
				expect(t, "update "+body, rec, http.StatusOK)
			}

			if got := getFunction(t, s, testFunctionName).Description; got != tt.want {
				t.Errorf("Description = %q, want %q", got, tt.want)
			}
		})
	}
}
