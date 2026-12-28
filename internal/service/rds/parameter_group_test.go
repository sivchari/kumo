package rds

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestValidateParameterGroupName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		input   string
		wantErr bool
	}{
		{name: "lowercase letters", input: "mygroup"},
		{name: "uppercase is accepted", input: "MyGroup"},
		{name: "hyphens and digits", input: "my-group-2"},
		{name: "single letter", input: "a"},
		{name: "longest name", input: strings.Repeat("a", maxParameterGroupNameLength)},
		{name: "too long", input: strings.Repeat("a", maxParameterGroupNameLength+1), wantErr: true},
		{name: "starts with a digit", input: "1group", wantErr: true},
		{name: "starts with a hyphen", input: "-group", wantErr: true},
		{name: "ends with a hyphen", input: "group-", wantErr: true},
		{name: "two consecutive hyphens", input: "my--group", wantErr: true},
		{name: "underscore", input: "my_group", wantErr: true},
		{name: "space", input: "my group", wantErr: true},
		{name: "period", input: "my.group", wantErr: true},
		{name: "default family group", input: "default.mysql8.0", wantErr: true},
		{name: "non-ASCII letter", input: "gröup", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := validateParameterGroupName("DBParameterGroupName", tt.input)
			if !tt.wantErr {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}

				return
			}

			var rdsErr *Error
			if !errors.As(err, &rdsErr) {
				t.Fatalf("error = %v, want *Error", err)
			}

			if rdsErr.Code != errInvalidParameterValue || !strings.Contains(rdsErr.Message, wantInvalidIdentifier) {
				t.Errorf("error = %+v, want an InvalidParameterValue about an invalid identifier", rdsErr)
			}
		})
	}
}

func strPtr(s string) *string { return &s }

const (
	testParamMaxConnections = "max_connections"
	testParamSQLMode        = "sql_mode"
)

func tooManyParameterInputs() []ParameterInput {
	inputs := make([]ParameterInput, maxParametersPerRequest+1)
	for i := range inputs {
		inputs[i] = ParameterInput{ParameterName: fmt.Sprintf("p%d", i), ParameterValue: strPtr("1"), ApplyMethod: applyMethodImmediate}
	}

	return inputs
}

func TestValidateParameterInputs_Accepts(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		inputs       []ParameterInput
		requireValue bool
		want         []Parameter
	}{
		{
			name:         "value and apply method round-trip",
			inputs:       []ParameterInput{{ParameterName: testParamMaxConnections, ParameterValue: strPtr("100"), ApplyMethod: applyMethodPendingReboot}},
			requireValue: true,
			want:         []Parameter{{ParameterName: testParamMaxConnections, ParameterValue: "100", ApplyMethod: applyMethodPendingReboot}},
		},
		{
			name:         "empty value is a value",
			inputs:       []ParameterInput{{ParameterName: testParamSQLMode, ParameterValue: strPtr(""), ApplyMethod: applyMethodImmediate}},
			requireValue: true,
			want:         []Parameter{{ParameterName: testParamSQLMode, ApplyMethod: applyMethodImmediate}},
		},
		{
			name:         "limit is accepted",
			inputs:       tooManyParameterInputs()[:maxParametersPerRequest],
			requireValue: true,
		},
		{
			name:   "reset needs only a name",
			inputs: []ParameterInput{{ParameterName: "a"}},
			want:   []Parameter{{ParameterName: "a"}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := validateParameterInputs(tt.inputs, tt.requireValue)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if len(got) != len(tt.inputs) {
				t.Fatalf("got %d parameters, want %d", len(got), len(tt.inputs))
			}

			if tt.want != nil && !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestValidateParameterInputs_Rejects(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		inputs       []ParameterInput
		requireValue bool
		wantCode     string
	}{
		{name: "over the limit", inputs: tooManyParameterInputs(), requireValue: true, wantCode: errInvalidParameterValue},
		{name: "over the limit on reset", inputs: tooManyParameterInputs(), wantCode: errInvalidParameterValue},
		{
			name:         "missing name",
			inputs:       []ParameterInput{{ParameterValue: strPtr("1"), ApplyMethod: applyMethodImmediate}},
			requireValue: true,
			wantCode:     errMissingParameter,
		},
		{
			name:         "missing value",
			inputs:       []ParameterInput{{ParameterName: "a", ApplyMethod: applyMethodImmediate}},
			requireValue: true,
			wantCode:     errMissingParameter,
		},
		{
			name:         "missing apply method",
			inputs:       []ParameterInput{{ParameterName: "a", ParameterValue: strPtr("1")}},
			requireValue: true,
			wantCode:     errMissingParameter,
		},
		{
			name:         "unknown apply method",
			inputs:       []ParameterInput{{ParameterName: "a", ParameterValue: strPtr("1"), ApplyMethod: "later"}},
			requireValue: true,
			wantCode:     errInvalidParameterValue,
		},
		{
			name:     "unknown apply method on reset",
			inputs:   []ParameterInput{{ParameterName: "a", ApplyMethod: "later"}},
			wantCode: errInvalidParameterValue,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := validateParameterInputs(tt.inputs, tt.requireValue)

			var rdsErr *Error
			if !errors.As(err, &rdsErr) || rdsErr.Code != tt.wantCode {
				t.Fatalf("error = %v, want code %s", err, tt.wantCode)
			}
		})
	}
}

// The body is what the Query dispatcher produces for the form fields
// Parameters.Parameter.N.ParameterName/ParameterValue/ApplyMethod, which turns
// canonical integers and booleans into JSON values.
func TestReadQueryRequest_ParametersKeepNumericValues(t *testing.T) {
	t.Parallel()

	got := decodeBody[ModifyDBParameterGroupInput](t, `{
		"DBParameterGroupName": "pg",
		"Parameters.Parameter.2.ParameterName": "slow_query_log",
		"Parameters.Parameter.2.ParameterValue": true,
		"Parameters.Parameter.2.ApplyMethod": "immediate",
		"Parameters.Parameter.1.ParameterName": "max_connections",
		"Parameters.Parameter.1.ParameterValue": 100,
		"Parameters.Parameter.1.ApplyMethod": "pending-reboot",
		"Parameters.Parameter.3.ParameterName": "sql_mode",
		"Parameters.Parameter.3.ParameterValue": "",
		"Parameters.Parameter.3.ApplyMethod": "immediate"
	}`)

	want := []ParameterInput{
		{ParameterName: testParamMaxConnections, ParameterValue: strPtr("100"), ApplyMethod: applyMethodPendingReboot},
		{ParameterName: "slow_query_log", ParameterValue: strPtr("true"), ApplyMethod: applyMethodImmediate},
		{ParameterName: testParamSQLMode, ParameterValue: strPtr(""), ApplyMethod: applyMethodImmediate},
	}

	if !reflect.DeepEqual(got.Parameters, want) {
		t.Errorf("parameters = %+v, want %+v", got.Parameters, want)
	}
}

func TestReadQueryRequest_ResetAllParameters(t *testing.T) {
	t.Parallel()

	got := decodeBody[ResetDBParameterGroupInput](t, `{"DBParameterGroupName": "pg", "ResetAllParameters": true}`)

	if got.ResetAllParameters == nil || !*got.ResetAllParameters || len(got.Parameters) != 0 {
		t.Errorf("got %+v, want ResetAllParameters true and no parameters", got)
	}
}
