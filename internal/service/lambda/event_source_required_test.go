package lambda

import (
	"fmt"
	"net/http"
	"testing"
)

func TestCreateEventSourceMapping_EventSource(t *testing.T) {
	t.Parallel()

	svc := newMappingService(t)

	for _, source := range []string{"", `,"EventSourceArn":""`} {
		body := fmt.Sprintf(`{"FunctionName":%q%s}`, testFunctionName, source)
		expect(t, "create "+body, serve(t, svc.CreateEventSourceMapping, http.MethodPost, "", body), http.StatusBadRequest)
	}
}
