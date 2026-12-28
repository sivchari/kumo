package cli

import (
	"testing"

	"github.com/spf13/cobra"
)

// The forms without a value are the ones that the CLI golden test does not run.
func TestRAMAllowExternalFlags_BareForms(t *testing.T) {
	t.Parallel()

	for arg, want := range map[string]bool{
		"--allow-external-principals":    true,
		"--no-allow-external-principals": false,
	} {
		var flags ramAllowExternalFlags

		cmd := &cobra.Command{}
		flags.add(cmd)

		if err := cmd.ParseFlags([]string{arg}); err != nil {
			t.Fatalf("ParseFlags(%s): %v", arg, err)
		}

		if got := flags.value(cmd); got == nil || *got != want {
			t.Errorf("value for %s is not %v", arg, want)
		}
	}
}
