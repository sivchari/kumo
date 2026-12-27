package cli

import (
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// aliasFlags makes cmd accept each key of aliases as another spelling of the
// flag it maps to, without listing the spelling in the help.
func aliasFlags(cmd *cobra.Command, aliases map[string]string) {
	cmd.Flags().SetNormalizeFunc(func(_ *pflag.FlagSet, name string) pflag.NormalizedName {
		if current, ok := aliases[name]; ok {
			return pflag.NormalizedName(current)
		}

		return pflag.NormalizedName(name)
	})
}

// renamedCommand turns cmd into the command answering to the earlier name
// use, left out of the help.
func renamedCommand(cmd *cobra.Command, use string) *cobra.Command {
	cmd.Use = use
	cmd.Hidden = true

	return cmd
}
