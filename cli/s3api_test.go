package cli

import (
	"strings"
	"testing"
)

func TestS3APIInvalidJSON(t *testing.T) {
	const (
		cors         = "cors"
		notification = "notification"
	)

	tests := []struct {
		name          string
		configuration string
		value         string
		want          string
	}{
		{"cors", cors, "{bad", "parse --cors-configuration: invalid JSON"},
		{"cors empty", cors, "", "parse --cors-configuration: a JSON value is required"},
		{"cors unknown field", cors, `{"CORSRules":[{"MaxAgeSecond":60}]}`, `unknown field "MaxAgeSecond"`},
		{"cors trailing data", cors, `{"CORSRules":[]}}`, "unexpected data after the JSON value"},
		{"notification", notification, "{bad", "parse --notification-configuration: invalid JSON"},
		{"notification empty", notification, "", "parse --notification-configuration: a JSON value is required"},
	}

	commands := map[string]string{
		cors:         "put-bucket-cors",
		notification: "put-bucket-notification-configuration",
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := executeArgs("s3api", commands[tt.configuration], "--"+tt.configuration+"-configuration", tt.value)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v, want it to contain %q", err, tt.want)
			}
		})
	}
}
