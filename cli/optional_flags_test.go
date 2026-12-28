package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

// sentMembers runs a command line against a server that accepts every request,
// and returns the members of the request body.
func sentMembers(t *testing.T, args []string) (map[string]any, error) {
	t.Helper()

	var members map[string]any

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&members); err != nil {
			t.Errorf("request body: %v", err)
		}

		w.Header().Set("Content-Type", "application/x-amz-json-1.1")
		_, _ = w.Write([]byte("{}"))
	}))
	defer server.Close()

	root := NewRootCmd()
	root.SetArgs(append(args, "--endpoint-url", server.URL))
	root.SetOut(io.Discard)
	root.SetErr(io.Discard)

	if err := root.Execute(); err != nil {
		return members, fmt.Errorf("%v: %w", args, err)
	}

	return members, nil
}

// ignoreUserAWSFiles keeps the files of the user running the test from taking
// part.
func ignoreUserAWSFiles(t *testing.T) {
	t.Helper()
	t.Setenv("AWS_CONFIG_FILE", filepath.Join(t.TempDir(), "config"))
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", filepath.Join(t.TempDir(), "credentials"))
	t.Setenv("AWS_PROFILE", "")
}

// The AWS CLI names these negations itself rather than --no-x. The test does
// not run in parallel: NewRootCmd binds its flags to package variables.
func TestNegatedFlags_NamedAsTheAWSCLI(t *testing.T) {
	ignoreUserAWSFiles(t)

	got, err := sentMembers(t, []string{"ecs", "update-service", "--service", "s", "--disable-execute-command"})
	if err != nil {
		t.Fatal(err)
	}

	if want := map[string]any{"service": "s", "enableExecuteCommand": false}; !maps.Equal(got, want) {
		t.Errorf("sent %v, want %v", got, want)
	}

	// ecs create-service and run-task have no value to send for false, and ec2
	// does not send JSON.
	for command, negation := range map[string]string{
		"ecs create-service": "disable-execute-command",
		"ecs run-task":       "disable-execute-command",
		"ec2 run-instances":  "enable-api-termination",
	} {
		found, _, err := NewRootCmd().Find(strings.Fields(command))
		if err != nil {
			t.Fatal(err)
		}

		if found.Flags().Lookup(negation) == nil {
			t.Errorf("%s has no --%s", command, negation)
		}
	}
}

// The test does not run in parallel: NewRootCmd binds its flags to package
// variables.
func TestOptionalFlags_SendWhatWasSet(t *testing.T) {
	ignoreUserAWSFiles(t)

	const (
		require = "RequireEachIncludedType"
		flag    = "--require-each-included-type"
		negated = "--no-require-each-included-type"
	)

	tests := []struct {
		name string
		args []string
		want map[string]any
	}{
		{name: "nothing set", want: map[string]any{}},
		{name: "boolean", args: []string{flag}, want: map[string]any{require: true}},
		{name: "negated boolean", args: []string{negated}, want: map[string]any{require: false}},
		{name: "boolean set to false", args: []string{flag + "=false"}, want: map[string]any{require: false}},
		{name: "zero", args: []string{"--password-length", "0"}, want: map[string]any{"PasswordLength": 0.0}},
		{name: "empty string", args: []string{"--exclude-characters", ""}, want: map[string]any{"ExcludeCharacters": ""}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := sentMembers(t, append([]string{"secretsmanager", "get-random-password"}, tt.args...))
			if err != nil {
				t.Fatal(err)
			}

			if !maps.Equal(got, tt.want) {
				t.Errorf("%v sent %v, want %v", tt.args, got, tt.want)
			}
		})
	}

	t.Run("both forms", func(t *testing.T) {
		if got, err := sentMembers(t, []string{"secretsmanager", "get-random-password", flag, negated}); err == nil {
			t.Errorf("sent %v, want an error", got)
		}
	})
}
