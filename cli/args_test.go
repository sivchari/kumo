package cli

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func executeArgs(args ...string) (string, error) {
	var out bytes.Buffer

	root := NewRootCmd()
	root.SetArgs(args)
	root.SetOut(&out)
	root.SetErr(&out)

	if err := root.Execute(); err != nil {
		return out.String(), fmt.Errorf("execute %q: %w", args, err)
	}

	return out.String(), nil
}

func TestUnexpectedArgsFail(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"unknown subcommand", []string{"s3", "bogus", "a", "b"}, `unknown command "bogus" for "kumo s3"`},
		{"misspelled subcommand", []string{"sqs", "create-queu"}, "Did you mean this?\n\tcreate-queue"},
		{"stray argument", []string{"sqs", "list-queues", "stray"}, `unexpected argument "stray" for "kumo sqs list-queues"`},
		{
			"second value after a flag",
			[]string{"dynamodb", "create-table", "--key-schema", "AttributeName=a,KeyType=HASH", "AttributeName=b,KeyType=RANGE"},
			`unexpected argument "AttributeName=b,KeyType=RANGE"`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := executeArgs(tt.args...)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("Execute(%q) error = %v, want it to contain %q", tt.args, err, tt.want)
			}
		})
	}
}

func TestPrintsHelp(t *testing.T) {
	tests := []struct {
		command string
		want    string
	}{
		{"s3", "kumo s3 [command]"},
		{"s3 help", "kumo s3 [command]"},
		{"sqs help", "kumo sqs [command]"},
		{"sqs list-queues help", "kumo sqs list-queues [flags]"},
	}

	for _, tt := range tests {
		t.Run(tt.command, func(t *testing.T) {
			out, err := executeArgs(strings.Fields(tt.command)...)
			if err != nil || !strings.Contains(out, tt.want) {
				t.Errorf("Execute(%q) = %q, %v, want help containing %q", tt.command, out, err, tt.want)
			}
		})
	}
}

// TestEveryCommandValidatesArgs guards against a command that would accept and
// ignore unexpected arguments.
func TestEveryCommandValidatesArgs(t *testing.T) {
	var walk func(cmd *cobra.Command)

	walk = func(cmd *cobra.Command) {
		for _, c := range cmd.Commands() {
			if c.Args == nil || !c.Runnable() {
				t.Errorf("%s does not validate its arguments", c.CommandPath())
			}

			walk(c)
		}
	}

	walk(NewRootCmd())
}
