//go:build integration

package integration

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sivchari/golden"
)

// An API Gateway integration reaches the version its ARN names, or fails.
func TestExecuteAPI_LambdaQualifier(t *testing.T) {
	client := executeAPIClient(t)

	handler := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"statusCode":200,"body":"reached"}`))
	}))
	t.Cleanup(handler.Close)

	functionName := uniqueName("qualified-target")
	createLambdaWithEndpoint(t, functionName, handler.URL)

	latest := buildLambdaAPI(t, client, uniqueName("latest"), functionName+":$LATEST", "dev")
	status, body := callStage(t, http.MethodGet, latest, "dev", "/items")
	golden.New(t).Assert(t.Name()+"_latest", map[string]any{"Status": status, "Body": body})

	ghost := buildLambdaAPI(t, client, uniqueName("ghost"), functionName+":ghost", "dev")
	status, body = callStage(t, http.MethodGet, ghost, "dev", "/items")
	golden.New(t).Assert(t.Name()+"_ghost", map[string]any{"Status": status, "Body": body})
}
