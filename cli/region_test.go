package cli

import (
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// signedRegion runs a command line against a server that refuses every
// request, and returns the region the request was signed for.
func signedRegion(t *testing.T, args []string) string {
	t.Helper()

	var authorization string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("Authorization")

		w.WriteHeader(http.StatusBadRequest)
	}))
	defer server.Close()

	root := NewRootCmd()
	root.SetArgs(append(args, "--endpoint-url", server.URL))
	root.SetOut(io.Discard)
	root.SetErr(io.Discard)

	err := root.Execute()

	// The scope is "AccessKeyID/Date/Region/Service/aws4_request".
	_, credential, ok := strings.Cut(authorization, "Credential=")
	if parts := strings.Split(credential, "/"); ok && len(parts) > 2 {
		return parts[2]
	}

	t.Fatalf("%v sent no signed request: %v", args, err)

	return ""
}

// The tests here do not run in parallel: NewRootCmd binds its flags to package
// variables and reads the environment.
func TestRegion_SignedFor(t *testing.T) {
	// The files of the user running the test must not take part.
	t.Setenv("AWS_CONFIG_FILE", filepath.Join(t.TempDir(), "config"))
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", filepath.Join(t.TempDir(), "credentials"))
	t.Setenv("AWS_PROFILE", "")

	const fromEnv, fromDefaultEnv, fromFlag = "ap-south-1", "eu-west-1", "sa-east-1"

	tests := []struct {
		name          string
		awsRegion     string
		defaultRegion string
		args          []string
		want          string
	}{
		// The region the server emulates unless told otherwise.
		{name: "no setting", want: "us-east-1"},
		{name: "AWS_DEFAULT_REGION", defaultRegion: fromDefaultEnv, want: fromDefaultEnv},
		{name: "both variables", awsRegion: fromEnv, defaultRegion: fromDefaultEnv, want: fromEnv},
		{name: "--region over the variables", awsRegion: fromEnv, args: []string{"--region", fromFlag}, want: fromFlag},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("AWS_REGION", tt.awsRegion)
			t.Setenv("AWS_DEFAULT_REGION", tt.defaultRegion)

			args := append([]string{"ec2", "describe-regions"}, tt.args...)
			if got := signedRegion(t, args); got != tt.want {
				t.Errorf("%v signed for %s, want %s", args, got, tt.want)
			}
		})
	}
}

// A command with its own --region would hide the root flag.
func TestRegion_NoCommandHidesTheFlag(t *testing.T) {
	var walk func(cmd *cobra.Command)

	walk = func(cmd *cobra.Command) {
		for _, sub := range cmd.Commands() {
			if sub.LocalNonPersistentFlags().Lookup("region") != nil || sub.PersistentFlags().Lookup("region") != nil {
				t.Errorf("%s defines its own --region", sub.CommandPath())
			}

			walk(sub)
		}
	}

	walk(NewRootCmd())
}
