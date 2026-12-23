package cli

import (
	"io"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func executeArgs(args ...string) error {
	root := NewRootCmd()
	root.SetArgs(args)
	root.SetOut(io.Discard)
	root.SetErr(io.Discard)

	//nolint:wrapcheck // The tests assert on the error as the user sees it.
	return root.Execute()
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
			err := executeArgs(tt.args...)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("Execute(%q) error = %v, want it to contain %q", tt.args, err, tt.want)
			}
		})
	}
}

func TestCommandGroupWithoutArgsPrintsHelp(t *testing.T) {
	if err := executeArgs("s3"); err != nil {
		t.Errorf("Execute(s3) error = %v, want nil", err)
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
