package ec2

import (
	"errors"
	"testing"
)

// testZone is a zone of defaultRegion used as the wildcard subject.
const testZone = defaultRegion + "a"

func TestZoneIDPrefix(t *testing.T) {
	t.Parallel()

	tests := map[string]string{
		defaultRegion:    "use1",
		"us-west-2":      "usw2",
		"eu-west-1":      "euw1",
		"eu-central-1":   "euc1",
		"eu-north-1":     "eun1",
		"ap-northeast-1": "apne1",
		"ap-southeast-2": "apse2",
		"ap-south-1":     "aps1",
		"sa-east-1":      "sae1",
		"ca-central-1":   "cac1",
		"us-gov-west-1":  "usgw1",
	}

	for region, want := range tests {
		if got := zoneIDPrefix(region); got != want {
			t.Errorf("zoneIDPrefix(%q) = %q, want %q", region, got, want)
		}
	}
}

func TestZonesInRegion(t *testing.T) {
	t.Parallel()

	tests := []struct {
		region string
		names  []string
		ids    []string
	}{
		{
			region: defaultRegion,
			names:  []string{"a", "b", "c", "d", "e", "f"},
			ids:    []string{"use1-az1", "use1-az2", "use1-az3", "use1-az4", "use1-az5", "use1-az6"},
		},
		{
			region: "us-west-2",
			names:  []string{"a", "b", "c", "d"},
			ids:    []string{"usw2-az1", "usw2-az2", "usw2-az3", "usw2-az4"},
		},
		{
			// ap-northeast-1 has no "b"; IDs follow the letter, leaving a gap.
			region: "ap-northeast-1",
			names:  []string{"a", "c", "d"},
			ids:    []string{"apne1-az1", "apne1-az3", "apne1-az4"},
		},
		{
			region: "us-west-1",
			names:  []string{"a", "b", "c"},
			ids:    []string{"usw1-az1", "usw1-az2", "usw1-az3"},
		},
		{
			region: "custom-1",
			names:  []string{"a", "b", "c"},
			ids:    []string{"custom1-az1", "custom1-az2", "custom1-az3"},
		},
	}

	for _, tt := range tests {
		zones := zonesInRegion(tt.region)
		if len(zones) != len(tt.names) {
			t.Fatalf("zonesInRegion(%q) returned %d zones, want %d", tt.region, len(zones), len(tt.names))
		}

		for i, z := range zones {
			if want := tt.region + tt.names[i]; z.Name != want {
				t.Errorf("%s zone %d name = %q, want %q", tt.region, i, z.Name, want)
			}

			if z.ID != tt.ids[i] {
				t.Errorf("%s zone %d id = %q, want %q", tt.region, i, z.ID, tt.ids[i])
			}
		}
	}
}

func TestWildcardMatch(t *testing.T) {
	t.Parallel()

	tests := []struct {
		pattern string
		want    bool
	}{
		{testZone, true},
		{defaultRegion + "*", true},
		{"*", true},
		{"*-1a", true},
		{"us-?ast-1a", true},
		{"us-??-1a", false},
		{defaultRegion, false},
		{"*east*b", false},
		{"*east*a", true},
		// "?" matches zero or one character.
		{testZone + "?", true},
		{"us-?east-1a", true},
		{"us-e??-1a", false},
		{testZone + "??b", false},
		// A backslash makes a wildcard literal.
		{`us-\*-1a`, false},
		{`us-east-1\?`, false},
	}

	for _, tt := range tests {
		if got := wildcardMatch(tt.pattern, testZone); got != tt.want {
			t.Errorf("wildcardMatch(%q, %q) = %v, want %v", tt.pattern, testZone, got, tt.want)
		}
	}

	if !wildcardMatch("*", "") {
		t.Error(`wildcardMatch("*", "") = false, want true`)
	}
}

func TestSelectZones_Errors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		names   []string
		ids     []string
		filters map[string][]string
	}{
		{name: "unknown zone name", names: []string{defaultRegion + "z"}},
		{name: "zone of another region", names: []string{"eu-west-1a"}},
		{name: "unknown zone id", ids: []string{"use1-az9"}},
		{name: "unknown filter", filters: map[string][]string{filterBogus: {"x"}}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := selectZones(defaultRegion, tt.names, tt.ids, tt.filters)

			var ec2Err *Error
			if !errors.As(err, &ec2Err) || ec2Err.Code != errInvalidParameter {
				t.Fatalf("got err %v, want %s", err, errInvalidParameter)
			}
		})
	}
}

func TestSelectRegions_OptIn(t *testing.T) {
	t.Parallel()

	defaults, err := selectRegions(defaultRegion, nil, false, nil)
	if err != nil {
		t.Fatal(err)
	}

	all, err := selectRegions(defaultRegion, nil, true, nil)
	if err != nil {
		t.Fatal(err)
	}

	if len(all) != len(enabledRegions)+len(optInRegions) {
		t.Errorf("AllRegions returned %d regions, want %d", len(all), len(enabledRegions)+len(optInRegions))
	}

	if len(defaults) != len(enabledRegions) {
		t.Errorf("default call returned %d regions, want %d", len(defaults), len(enabledRegions))
	}

	// The region kumo emulates is usable even when it normally needs opt-in.
	own, err := selectRegions("af-south-1", []string{"af-south-1"}, false, nil)
	if err != nil {
		t.Fatal(err)
	}

	if len(own) != 1 || own[0].OptInStatus != optInOptedIn {
		t.Errorf("own opt-in region = %+v, want one opted-in entry", own)
	}
}
