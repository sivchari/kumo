package cli

import (
	"reflect"
	"strconv"
	"testing"

	"github.com/spf13/cobra"
)

func TestRAMAllowExternalFlags_Forms(t *testing.T) {
	t.Parallel()

	yes, no := true, false

	tests := []struct {
		arg  string
		want *bool
	}{
		{arg: "", want: nil},
		{arg: "--allow-external-principals", want: &yes},
		{arg: "--allow-external-principals=false", want: &no},
		{arg: "--no-allow-external-principals", want: &no},
		{arg: "--no-allow-external-principals=false", want: &yes},
	}

	for _, tt := range tests {
		t.Run(tt.arg, func(t *testing.T) {
			t.Parallel()

			var flags ramAllowExternalFlags

			cmd := &cobra.Command{}
			flags.add(cmd)

			var args []string
			if tt.arg != "" {
				args = []string{tt.arg}
			}

			if err := cmd.ParseFlags(args); err != nil {
				t.Fatalf("ParseFlags: %v", err)
			}

			if got := flags.value(cmd); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("value = %s, want %s", formatOptionalBool(got), formatOptionalBool(tt.want))
			}
		})
	}
}

func formatOptionalBool(value *bool) string {
	if value == nil {
		return "nil"
	}

	return strconv.FormatBool(*value)
}
