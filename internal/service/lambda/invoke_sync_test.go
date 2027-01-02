package lambda

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// What an InvokeEndpoint answers decides whether the function failed, which
// keeps records for another attempt.
func TestInvokeSync_Endpoint(t *testing.T) {
	t.Parallel()

	const answer = `{"answer":1}`

	for _, tt := range []struct {
		name      string
		status    int
		header    string
		body      string
		wantError string
		wantBody  string
	}{
		{name: "success", status: http.StatusOK, body: answer, wantBody: answer},
		{name: "error status", status: http.StatusInternalServerError, body: answer, wantError: functionErrorUnhandled, wantBody: answer},
		{name: "error header", status: http.StatusOK, header: "Handled", body: answer, wantError: "Handled", wantBody: answer},
		{
			name: "response too large", status: http.StatusOK, body: strings.Repeat("a", maxSyncResponseSize+1),
			wantError: functionErrorUnhandled, wantBody: string(oversizedPayload()),
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if tt.header != "" {
					w.Header().Set(headerFunctionError, tt.header)
				}

				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			t.Cleanup(endpoint.Close)

			storage := NewMemoryStorage("")
			if _, err := storage.CreateFunction(t.Context(), &CreateFunctionRequest{
				FunctionName: testFunctionName, Role: testRoleARN, InvokeEndpoint: endpoint.URL,
			}); err != nil {
				t.Fatalf("CreateFunction: %v", err)
			}

			s := New(storage, "")

			t.Cleanup(func() { _ = s.Close() })

			got, functionError, err := s.InvokeSync(t.Context(), testFunctionName, []byte(`{}`))
			if err != nil {
				t.Fatalf("InvokeSync: %v", err)
			}

			if functionError != tt.wantError {
				t.Errorf("function error = %q, want %q", functionError, tt.wantError)
			}

			if string(got) != tt.wantBody {
				t.Errorf("response = %.100q of %d bytes, want %.100q", got, len(got), tt.wantBody)
			}
		})
	}
}
