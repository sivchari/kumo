package sfn

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sivchari/kumo/internal/httpclient/httpclienttest"
)

// S3 answers PutObject without a body, and GetObject of an empty object too.
func TestExecutionEngine_ClosingAnotherServerDoesNotFailS3Call(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		call func(t *testing.T, e *executionEngine) error
	}{
		{"put object", func(t *testing.T, e *executionEngine) error {
			t.Helper()

			return e.putS3Object(httpclienttest.CloseOnIdle(t), "bucket", "key", []byte("[]"))
		}},
		{"get empty object", func(t *testing.T, e *executionEngine) error {
			t.Helper()

			_, err := e.getS3Object(httpclienttest.CloseOnIdle(t), "bucket", "key")

			return err
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s3 := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
			t.Cleanup(s3.Close)

			if err := tt.call(t, newExecutionEngine(s3.URL)); err != nil {
				t.Error(err)
			}
		})
	}
}
