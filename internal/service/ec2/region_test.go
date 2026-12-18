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

func TestZonesInRegion_Count(t *testing.T) {
	t.Parallel()

	tests := map[string]int{
		defaultRegion:  6,
		"us-west-2":    4,
		"eu-central-1": defaultZoneCount,
		"custom-1":     defaultZoneCount,
	}

	for region, want := range tests {
		zones := zonesInRegion(region)
		if len(zones) != want {
			t.Fatalf("zonesInRegion(%q) returned %d zones, want %d", region, len(zones), want)
		}

		if zones[0].Name != region+"a" {
			t.Errorf("first zone of %q = %q, want %q", region, zones[0].Name, region+"a")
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
		{name: "unknown filter", filters: map[string][]string{"bogus": {"x"}}},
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
