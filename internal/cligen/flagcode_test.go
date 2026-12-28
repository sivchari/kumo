package cligen

import (
	"strings"
	"testing"
)

// The CLI tests send strings, integers and booleans; no command they run has a
// blob or a timestamp flag, whose empty value is sent or refused all the same.
func TestBuildFlagView_SendsWhatWasSet(t *testing.T) {
	t.Parallel()

	kinds := map[string]FlagKind{"blob": FlagBytesBase64, "timestamp": FlagTime}

	for name, kind := range kinds {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			field := FieldFlag{Kind: kind, FieldName: "MaxItems", FlagName: "max-items", Pointer: true}

			view, err := buildFlagView(&field, "list-things", newImportSet(""))
			if err != nil {
				t.Fatal(err)
			}

			if !strings.HasPrefix(view.Assign, `if cmd.Flags().Changed("max-items") {`) {
				t.Errorf("assignment is not guarded by the flag being set:\n%s", view.Assign)
			}
		})
	}
}
