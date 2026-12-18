package rds

import (
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

const (
	wantInvalidIdentifier = "not a valid identifier"
	wantReserved          = "reserved"
)

func TestValidateSubnetGroupName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		input   string
		wantErr string
	}{
		{name: "lowercase letters", input: "mydbsubnetgroup"},
		{name: "uppercase is accepted", input: "MyDBSubnetGroup"},
		{name: "all allowed characters", input: "a1.b_c d-e"},
		{name: "single letter", input: "a"},
		{name: "longest name", input: strings.Repeat("a", maxSubnetGroupNameLength)},
		{name: "too long", input: strings.Repeat("a", maxSubnetGroupNameLength+1), wantErr: wantInvalidIdentifier},
		{name: "starts with a digit", input: "1group", wantErr: wantInvalidIdentifier},
		{name: "starts with a hyphen", input: "-group", wantErr: wantInvalidIdentifier},
		{name: "starts with a space", input: " group", wantErr: wantInvalidIdentifier},
		{name: "disallowed character", input: "group!", wantErr: wantInvalidIdentifier},
		{name: "slash", input: "my/group", wantErr: wantInvalidIdentifier},
		{name: "non-ASCII letter", input: "gröup", wantErr: wantInvalidIdentifier},
		{name: "reserved", input: "default", wantErr: wantReserved},
		{name: "reserved in another case", input: "Default", wantErr: wantReserved},
		{name: "default as a prefix is allowed", input: "default-2"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := validateSubnetGroupName(tt.input)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}

				return
			}

			var rdsErr *Error
			if !errors.As(err, &rdsErr) {
				t.Fatalf("error = %v, want *Error", err)
			}

			if rdsErr.Code != errInvalidParameterValue {
				t.Errorf("code = %q, want %q", rdsErr.Code, errInvalidParameterValue)
			}

			if !strings.Contains(rdsErr.Message, tt.wantErr) {
				t.Errorf("message = %q, want it to contain %q", rdsErr.Message, tt.wantErr)
			}
		})
	}
}

func TestResolveMaxRecords(t *testing.T) {
	t.Parallel()

	ptr := func(v int32) *int32 { return &v }

	tests := []struct {
		name    string
		input   *int32
		want    int
		wantErr bool
	}{
		{name: "default", input: nil, want: defaultMaxRecords},
		{name: "minimum", input: ptr(minMaxRecords), want: minMaxRecords},
		{name: "maximum", input: ptr(defaultMaxRecords), want: defaultMaxRecords},
		{name: "below minimum", input: ptr(minMaxRecords - 1), wantErr: true},
		{name: "above maximum", input: ptr(defaultMaxRecords + 1), wantErr: true},
		{name: "zero", input: ptr(0), wantErr: true},
		{name: "negative", input: ptr(-5), wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := resolveMaxRecords(tt.input)

			if tt.wantErr {
				var rdsErr *Error
				if !errors.As(err, &rdsErr) || rdsErr.Code != errInvalidParameterValue {
					t.Fatalf("error = %v, want InvalidParameterValue", err)
				}

				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if got != tt.want {
				t.Errorf("resolveMaxRecords = %d, want %d", got, tt.want)
			}
		})
	}
}

func subnetGroupsNamed(names ...string) []DBSubnetGroup {
	groups := make([]DBSubnetGroup, 0, len(names))
	for _, name := range names {
		groups = append(groups, DBSubnetGroup{DBSubnetGroupName: name})
	}

	return groups
}

func subnetGroupNames(groups []DBSubnetGroup) []string {
	names := make([]string, 0, len(groups))
	for i := range groups {
		names = append(names, groups[i].DBSubnetGroupName)
	}

	return names
}

func TestPageSubnetGroups_WalksAllPages(t *testing.T) {
	t.Parallel()

	const total = 45

	names := make([]string, 0, total)
	for i := range total {
		names = append(names, fmt.Sprintf("group-%03d", i))
	}

	var (
		seen   []string
		marker string
		pages  int
	)

	for {
		page, next, err := pageSubnetGroups(subnetGroupsNamed(names...), minMaxRecords, marker)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		pages++

		seen = append(seen, subnetGroupNames(page)...)

		if next == "" {
			break
		}

		marker = next
	}

	if pages != 3 {
		t.Errorf("pages = %d, want 3", pages)
	}

	if !slices.Equal(seen, names) {
		t.Errorf("walked %v, want %v", seen, names)
	}
}

func TestPageSubnetGroups_LastPageHasNoMarker(t *testing.T) {
	t.Parallel()

	page, next, err := pageSubnetGroups(subnetGroupsNamed("a", "b"), minMaxRecords, "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(page) != 2 || next != "" {
		t.Errorf("page = %v, marker = %q, want both groups and no marker", subnetGroupNames(page), next)
	}
}

func TestPageSubnetGroups_ExactFitHasNoMarker(t *testing.T) {
	t.Parallel()

	names := make([]string, 0, minMaxRecords)
	for i := range minMaxRecords {
		names = append(names, fmt.Sprintf("group-%03d", i))
	}

	page, next, err := pageSubnetGroups(subnetGroupsNamed(names...), minMaxRecords, "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(page) != minMaxRecords || next != "" {
		t.Errorf("len(page) = %d, marker = %q, want %d and no marker", len(page), next, minMaxRecords)
	}
}

func TestPageSubnetGroups_MarkerOfDeletedGroup(t *testing.T) {
	t.Parallel()

	// The marker names a group that no longer exists, so the page resumes at
	// the next group by name.
	marker := base64.RawURLEncoding.EncodeToString([]byte("b"))

	page, _, err := pageSubnetGroups(subnetGroupsNamed("a", "c", "d"), minMaxRecords, marker)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if want := []string{"c", "d"}; !slices.Equal(subnetGroupNames(page), want) {
		t.Errorf("page = %v, want %v", subnetGroupNames(page), want)
	}
}

func TestPageSubnetGroups_InvalidMarker(t *testing.T) {
	t.Parallel()

	_, _, err := pageSubnetGroups(subnetGroupsNamed("a"), minMaxRecords, "not base64!")

	var rdsErr *Error
	if !errors.As(err, &rdsErr) || rdsErr.Code != errInvalidParameterValue {
		t.Fatalf("error = %v, want InvalidParameterValue", err)
	}
}
