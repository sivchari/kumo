package ec2

import (
	"testing"
)

// The integration tests run in one region, so the rules of the others are
// checked here.
func TestZonesInRegion(t *testing.T) {
	t.Parallel()

	for region, want := range map[string]string{
		"eu-central-1":   "eu-central-1a euc1-az1",
		"ap-southeast-2": "ap-southeast-2a apse2-az1",
		"us-gov-west-1":  "us-gov-west-1a usgw1-az1",
		"custom-1":       "custom-1a custom1-az1",
	} {
		if zone := zonesInRegion(region)[0]; zone.Name+" "+zone.ID != want {
			t.Errorf("first zone of %s = %s %s, want %s", region, zone.Name, zone.ID, want)
		}
	}

	// ap-northeast-1 has no "b", and IDs follow the letter.
	if zone := zonesInRegion("ap-northeast-1")[1]; zone.Name != "ap-northeast-1c" || zone.ID != "apne1-az3" {
		t.Errorf("second zone of ap-northeast-1 = %s %s, want ap-northeast-1c apne1-az3", zone.Name, zone.ID)
	}

	// The region kumo runs in is usable even when it normally needs opt-in.
	own, err := selectRegions("af-south-1", []string{"af-south-1"}, false, nil)
	if err != nil || len(own) != 1 || own[0].OptInStatus != optInOptedIn {
		t.Errorf("own opt-in region = %+v, %v; want it opted in", own, err)
	}
}

// TestWildcardMatch checks the wildcards of EC2 filter values.
func TestWildcardMatch(t *testing.T) {
	t.Parallel()

	const zone = defaultRegion + "a"

	for pattern, want := range map[string]bool{
		defaultRegion:  false,
		"*east*a":      true,
		"*east*b":      false,
		"us-?ast-1a":   true,
		"us-??-1a":     false,
		"us-?east-1a":  true, // "?" matches zero or one character.
		`us-\*-1a`:     false,
		`us-east-1\?`:  false, // A backslash makes a wildcard literal.
		"us-east-1a??": true,
	} {
		if got := wildcardMatch(pattern, zone); got != want {
			t.Errorf("wildcardMatch(%q, %q) = %v, want %v", pattern, zone, got, want)
		}
	}
}
