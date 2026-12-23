package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// rejectUnexpectedArgs makes every command below cmd fail on arguments it does
// not use. By default cobra accepts them on any subcommand, so an unknown
// command such as "kumo s3 bogus" prints help and exits 0, and
// "--key-schema A B" silently drops B. Commands that set Args keep it.
func rejectUnexpectedArgs(cmd *cobra.Command) {
	for _, c := range cmd.Commands() {
		rejectUnexpectedArgs(c)

		if c.Args != nil {
			continue
		}

		if !c.HasSubCommands() {
			c.Args = noPositionalArgs

			continue
		}

		c.Args = knownSubcommand

		// cobra only validates the arguments of a runnable command.
		if !c.Runnable() {
			c.DisableFlagsInUseLine = true
			c.RunE = func(cmd *cobra.Command, _ []string) error {
				return cmd.Help()
			}
		}
	}
}

// isHelp reports whether args is a trailing "help", which the AWS CLI accepts
// on every command. Validators answer it with pflag.ErrHelp, for which cobra
// prints the help and succeeds.
func isHelp(args []string) bool {
	return len(args) == 1 && args[0] == "help"
}

// noPositionalArgs rejects any positional argument.
func noPositionalArgs(cmd *cobra.Command, args []string) error {
	if len(args) == 0 {
		return nil
	}

	if isHelp(args) {
		return pflag.ErrHelp
	}

	return fmt.Errorf("unexpected argument %q for %q (to pass several values, repeat the flag)", args[0], cmd.CommandPath())
}

// knownSubcommand rejects the arguments left on a command group, the first of
// which is a subcommand that does not exist.
func knownSubcommand(cmd *cobra.Command, args []string) error {
	if len(args) == 0 {
		return nil
	}

	if isHelp(args) {
		return pflag.ErrHelp
	}

	// SuggestionsFor matches nothing at the zero value, which cobra only
	// replaces with its default for the root command.
	if cmd.SuggestionsMinimumDistance <= 0 {
		cmd.SuggestionsMinimumDistance = 2
	}

	hint := ""
	if suggestions := cmd.SuggestionsFor(args[0]); len(suggestions) > 0 {
		hint = "\n\nDid you mean this?\n\t" + strings.Join(suggestions, "\n\t") + "\n"
	}

	return fmt.Errorf("unknown command %q for %q%s", args[0], cmd.CommandPath(), hint)
}
