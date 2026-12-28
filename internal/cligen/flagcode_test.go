package cligen

import (
	"reflect"
	"strings"
	"testing"

	ebtypes "github.com/aws/aws-sdk-go-v2/service/eventbridge/types"
)

// An optional scalar is sent whenever the user set its flag, whatever the
// value, so that false, 0 and "" reach a server whose default is something else.
func TestBuildFlagView_SendsWhatWasSet(t *testing.T) {
	t.Parallel()

	enum := reflect.TypeOf(ebtypes.RuleState(""))
	scalars := map[string]FieldFlag{
		"string":        {Kind: FlagString},
		"int32":         {Kind: FlagInt32},
		"int64":         {Kind: FlagInt64},
		"bool":          {Kind: FlagBool},
		"enum":          {Kind: FlagStringEnum, ElemType: enum},
		"blob":          {Kind: FlagBytesBase64},
		"timestamp":     {Kind: FlagTime},
		"value int32":   {Kind: FlagInt32},
		"value boolean": {Kind: FlagBool},
	}

	for name, field := range scalars {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			field.FieldName, field.FlagName = "MaxItems", "max-items"
			field.Pointer = !strings.HasPrefix(name, "value ")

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

func TestBuildFlagView_Negation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		field    FieldFlag
		negation string
	}{
		{
			name:     "the AWS CLI's no- form",
			field:    FieldFlag{FieldName: "DryRun", FlagName: "dry-run", Kind: FlagBool, Pointer: true},
			negation: "no-dry-run",
		},
		{
			name:     "a flag with its own name for false",
			field:    FieldFlag{FieldName: "Egress", FlagName: "egress", Kind: FlagBool, Pointer: true, Negation: "Ingress"},
			negation: "ingress",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			view, err := buildFlagView(&tt.field, "create-thing", newImportSet(""))
			if err != nil {
				t.Fatal(err)
			}

			for _, want := range []string{
				`"` + tt.negation + `", false`,
				`cmd.MarkFlagsMutuallyExclusive("` + tt.field.FlagName + `", "` + tt.negation + `")`,
			} {
				if !strings.Contains(view.Register, want) {
					t.Errorf("registration lacks %s:\n%s", want, view.Register)
				}
			}

			if !strings.Contains(view.Assign, `if cmd.Flags().Changed("`+tt.negation+`") {`) {
				t.Errorf("assignment ignores --%s:\n%s", tt.negation, view.Assign)
			}
		})
	}
}
