package sfn

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLambdaTasks_PassTheQualifierOn(t *testing.T) {
	t.Parallel()

	const arn = "arn:aws:lambda:us-east-1:000000000000:function:f"

	var requested string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requested = r.URL.RequestURI()

		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(server.Close)

	engine := newExecutionEngine(server.URL)
	invoke := func(params map[string]any) error {
		_, err := engine.executeLambdaInvoke(t.Context(), params)

		return err
	}

	tests := []struct {
		name string
		run  func() error
		want string
	}{
		{
			name: "function resource",
			run: func() error {
				_, err := engine.executeLambdaFunctionTask(t.Context(), "Invoke", arn+":ghost", nil, `{}`)

				return err
			},
			want: "/2015-03-31/functions/f:ghost/invocations",
		},
		{
			name: "lambda:invoke with a qualified ARN",
			run:  func() error { return invoke(map[string]any{"FunctionName": arn + ":ghost"}) },
			want: "/2015-03-31/functions/f:ghost/invocations",
		},
		{
			name: "lambda:invoke with a Qualifier",
			run:  func() error { return invoke(map[string]any{"FunctionName": "f", "Qualifier": "ghost"}) },
			want: "/2015-03-31/functions/f/invocations?Qualifier=ghost",
		},
	}

	// The subtests share the server, so they run one after another.
	for _, tt := range tests {
		if err := tt.run(); err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}

		if requested != tt.want {
			t.Errorf("%s requested %s, want %s", tt.name, requested, tt.want)
		}
	}
}
