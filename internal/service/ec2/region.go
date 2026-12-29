package ec2

import (
	"cmp"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
)

// defaultRegion is the region kumo emulates when AWS_DEFAULT_REGION is unset.
const defaultRegion = "us-east-1"

// Opt-in statuses reported by DescribeRegions and DescribeAvailabilityZones.
const (
	optInNotRequired = "opt-in-not-required"
	optInOptedIn     = "opted-in"
	optInNotOptedIn  = "not-opted-in"
)

// zoneTypeAvailabilityZone is the ZoneType of a regular availability zone.
// kumo does not emulate Local Zones or Wavelength Zones.
const zoneTypeAvailabilityZone = "availability-zone"

// defaultZoneLetters are the zone suffixes of a region that has no entry in
// zoneLetters.
const defaultZoneLetters = "abc"

// zoneLetters lists the regions whose zone suffixes differ from
// defaultZoneLetters. The table follows aws/aws-emulator
// (services/common/src/aws_availability_zones.rs) and the AWS "Regions and
// Zones" documentation: us-east-1 has six zones, us-west-2 four, and
// ap-northeast-1 has no "b". A zone name is the region name plus its suffix.
var zoneLetters = map[string]string{
	"us-east-1":      "abcdef",
	"us-west-2":      "abcd",
	"ap-northeast-1": "acd",
}

// compassWords are the region name segments abbreviated to their initial in
// zone IDs.
var compassWords = []string{"north", "south", "east", "west", "central"}

// enabledRegions are the regions that are available to every account without
// opting in.
var enabledRegions = []string{
	"ap-northeast-1", "ap-northeast-2", "ap-northeast-3",
	"ap-south-1", "ap-southeast-1", "ap-southeast-2",
	"ca-central-1",
	"eu-central-1", "eu-north-1", "eu-west-1", "eu-west-2", "eu-west-3",
	"sa-east-1",
	"us-east-1", "us-east-2", "us-west-1", "us-west-2",
}

// optInRegions are the regions an account must opt in to before using them.
var optInRegions = []string{
	"af-south-1", "ap-east-1", "ap-south-2",
	"ap-southeast-3", "ap-southeast-4", "ap-southeast-5", "ap-southeast-7",
	"ca-west-1",
	"eu-central-2", "eu-south-1", "eu-south-2",
	"il-central-1", "me-central-1", "me-south-1", "mx-central-1",
}

// regionInfo describes one entry of DescribeRegions.
type regionInfo struct {
	Name        string
	Endpoint    string
	OptInStatus string
}

// zoneInfo describes one entry of DescribeAvailabilityZones.
type zoneInfo struct {
	Name               string
	ID                 string
	RegionName         string
	State              string
	ZoneType           string
	GroupName          string
	NetworkBorderGroup string
	OptInStatus        string
}

// regionFromEnv returns the region kumo emulates. Every EC2 resource that
// embeds a region or availability zone must derive it from here so that
// DescribeRegions, DescribeAvailabilityZones and the resources agree.
func regionFromEnv() string {
	if r := os.Getenv("AWS_DEFAULT_REGION"); r != "" {
		return r
	}

	return defaultRegion
}

// requestRegion returns the region the request was signed for, which is the
// region of the endpoint the client called, or fallback when it names none.
func requestRegion(r *http.Request, fallback string) string {
	_, credential, ok := strings.Cut(r.Header.Get("Authorization"), "Credential=")
	if !ok {
		return fallback
	}

	// AccessKeyID/Date/Region/Service/aws4_request
	parts := strings.Split(credential, "/")
	if len(parts) < 3 || parts[2] == "" {
		return fallback
	}

	return parts[2]
}

// SignedRegion returns the region the request was signed for, or "" when it
// names none. Services that act on EC2 storage for a client pass it on.
func SignedRegion(r *http.Request) string {
	return requestRegion(r, "")
}

// knownRegions returns every region kumo reports, in name order. The region
// kumo emulates is always enabled for the caller, so it is reported as
// opted-in when it normally requires opt-in and added when it is unknown.
func knownRegions(current string) []regionInfo {
	out := make([]regionInfo, 0, len(enabledRegions)+len(optInRegions)+1)
	seen := false

	add := func(name, status string) {
		if name == current {
			seen = true

			if status == optInNotOptedIn {
				status = optInOptedIn
			}
		}

		out = append(out, regionInfo{
			Name:        name,
			Endpoint:    "ec2." + name + ".amazonaws.com",
			OptInStatus: status,
		})
	}

	for _, n := range enabledRegions {
		add(n, optInNotRequired)
	}

	for _, n := range optInRegions {
		add(n, optInNotOptedIn)
	}

	if !seen {
		add(current, optInNotRequired)
	}

	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })

	return out
}

// zonesInRegion returns the availability zones of the region, in name order.
// A zone ID is "<region code>-az<N>" where N is the 1-based position of the
// zone's letter in the alphabet (a -> az1, c -> az3, d -> az4). IDs are
// therefore stable across calls and restarts, and a skipped letter leaves a
// gap instead of renumbering the later zones.
func zonesInRegion(region string) []*zoneInfo {
	letters, ok := zoneLetters[region]
	if !ok {
		letters = defaultZoneLetters
	}

	prefix := zoneIDPrefix(region)
	zones := make([]*zoneInfo, 0, len(letters))

	for _, l := range letters {
		zones = append(zones, &zoneInfo{
			Name:               region + string(l),
			ID:                 prefix + "-az" + strconv.Itoa(int(l-'a')+1),
			RegionName:         region,
			State:              stateAvailable,
			ZoneType:           zoneTypeAvailabilityZone,
			GroupName:          region,
			NetworkBorderGroup: region,
			OptInStatus:        optInNotRequired,
		})
	}

	return zones
}

// defaultZoneName returns the zone used when a request does not name one.
func defaultZoneName(region string) string {
	return zonesInRegion(region)[0].Name
}

// subnetZone returns the name of the zone of region a subnet is created in,
// which a request names by name, by ID, both or not at all.
func subnetZone(region, name, id string) (string, error) {
	var byName, byID string

	zones := zonesInRegion(region)
	names, ids := make([]string, 0, len(zones)), make([]string, 0, len(zones))

	for _, z := range zones {
		names, ids = append(names, z.Name), append(ids, z.ID)

		if z.Name == name {
			byName = z.Name
		}

		if z.ID == id {
			byID = z.Name
		}
	}

	switch {
	case name != "" && byName == "":
		return "", unknownSubnetZone("availabilityZone", name, names)
	case id != "" && byID == "":
		return "", unknownSubnetZone("availabilityZoneId", id, ids)
	case byName != "" && byID != "" && byName != byID:
		return "", &Error{
			Code:    errCodeInvalidParameterCombination,
			Message: fmt.Sprintf("The availability zone %s is not the zone with the ID %s", name, id),
		}
	}

	return cmp.Or(byName, byID, defaultZoneName(region)), nil
}

// unknownSubnetZone is the error of a zone that subnets cannot be created in.
func unknownSubnetZone(parameter, value string, zones []string) error {
	return &Error{
		Code: errInvalidParameter,
		Message: fmt.Sprintf("Value (%s) for parameter %s is invalid. Subnets can currently only be created "+
			"in the following availability zones: %s.", value, parameter, strings.Join(zones, ", ")),
	}
}

// zoneIDPrefix derives the AWS-style region code used in zone IDs, e.g.
// us-east-1 -> use1, ap-northeast-1 -> apne1, us-gov-west-1 -> usgw1.
func zoneIDPrefix(region string) string {
	parts := strings.Split(region, "-")
	if len(parts) < 2 {
		return region
	}

	var b strings.Builder

	b.WriteString(parts[0])

	for _, p := range parts[1 : len(parts)-1] {
		b.WriteString(abbreviateSegment(p))
	}

	b.WriteString(parts[len(parts)-1])

	return b.String()
}

// abbreviateSegment shortens a middle region name segment to its zone-ID
// form: a run of compass words becomes their initials ("northeast" -> "ne"),
// anything else its first letter ("gov" -> "g").
func abbreviateSegment(s string) string {
	var b strings.Builder

	rest := s

	for rest != "" {
		matched := false

		for _, w := range compassWords {
			if after, ok := strings.CutPrefix(rest, w); ok {
				b.WriteByte(w[0])

				rest = after
				matched = true

				break
			}
		}

		if !matched {
			return s[:1]
		}
	}

	return b.String()
}

// selectRegions applies RegionName.N, AllRegions and Filter.N semantics.
// Without allRegions, regions the account has not opted in to are omitted.
func selectRegions(current string, names []string, allRegions bool, filters map[string][]string) ([]regionInfo, error) {
	all := knownRegions(current)

	for _, n := range names {
		if !containsRegion(all, n) {
			return nil, &Error{
				Code:    errInvalidParameter,
				Message: fmt.Sprintf("Invalid region: [%s]", n),
			}
		}
	}

	if err := validateFilterNames(filters, "endpoint", "opt-in-status", "region-name"); err != nil {
		return nil, err
	}

	out := make([]regionInfo, 0, len(all))

	for _, r := range all {
		if !allRegions && r.OptInStatus == optInNotOptedIn {
			continue
		}

		if len(names) > 0 && !containsString(names, r.Name) {
			continue
		}

		if !matchFilters(filters, map[string]string{
			"endpoint":      r.Endpoint,
			"opt-in-status": r.OptInStatus,
			"region-name":   r.Name,
		}) {
			continue
		}

		out = append(out, r)
	}

	return out, nil
}

// selectZones applies ZoneName.N, ZoneId.N and Filter.N semantics. kumo only
// has regular availability zones that need no opt-in, so AllAvailabilityZones
// never changes the result and is not a parameter.
func selectZones(region string, names, ids []string, filters map[string][]string) ([]*zoneInfo, error) {
	all := zonesInRegion(region)

	for _, n := range names {
		if !containsZone(all, func(z *zoneInfo) string { return z.Name }, n) {
			return nil, &Error{
				Code:    errInvalidParameter,
				Message: fmt.Sprintf("Invalid availability zone: [%s]", n),
			}
		}
	}

	for _, id := range ids {
		if !containsZone(all, func(z *zoneInfo) string { return z.ID }, id) {
			return nil, &Error{
				Code:    errInvalidParameter,
				Message: fmt.Sprintf("Invalid availability zone: [%s]", id),
			}
		}
	}

	if err := validateFilterNames(filters,
		"group-name", "message", "opt-in-status", "parent-zone-id", "parent-zone-name",
		"region-name", filterNameState, "zone-id", "zone-name", "zone-type"); err != nil {
		return nil, err
	}

	out := make([]*zoneInfo, 0, len(all))

	for _, z := range all {
		if len(names) > 0 && !containsString(names, z.Name) {
			continue
		}

		if len(ids) > 0 && !containsString(ids, z.ID) {
			continue
		}

		if !matchFilters(filters, map[string]string{
			filterNameGroupName: z.GroupName,
			"opt-in-status":     z.OptInStatus,
			"region-name":       z.RegionName,
			filterNameState:     z.State,
			"zone-id":           z.ID,
			"zone-name":         z.Name,
			"zone-type":         z.ZoneType,
		}) {
			continue
		}

		out = append(out, z)
	}

	return out, nil
}

func containsRegion(regions []regionInfo, name string) bool {
	for _, r := range regions {
		if r.Name == name {
			return true
		}
	}

	return false
}

func containsZone(zones []*zoneInfo, key func(*zoneInfo) string, want string) bool {
	for _, z := range zones {
		if key(z) == want {
			return true
		}
	}

	return false
}

// validateFilterNames rejects filters the operation does not define, which is
// what AWS does instead of silently ignoring them.
func validateFilterNames(filters map[string][]string, valid ...string) error {
	names := make([]string, 0, len(filters))
	for name := range filters {
		names = append(names, name)
	}

	sort.Strings(names)

	for _, name := range names {
		if !containsString(valid, name) {
			return &Error{
				Code:    errInvalidParameter,
				Message: fmt.Sprintf("The filter '%s' is invalid", name),
			}
		}
	}

	return nil
}

// matchFilters reports whether attrs satisfies every filter: values within a
// filter are ORed, filters are ANDed. A valid filter name that kumo never
// populates (e.g. "message") matches nothing.
func matchFilters(filters map[string][]string, attrs map[string]string) bool {
	for name, values := range filters {
		got, ok := attrs[name]
		if !ok {
			return false
		}

		matched := false

		for _, v := range values {
			if wildcardMatch(v, got) {
				matched = true

				break
			}
		}

		if !matched {
			return false
		}
	}

	return true
}

// wildcardMatch implements the EC2 filter wildcards: "*" matches zero or more
// characters and "?" matches zero or one. A backslash before "*", "?" or "\"
// makes it literal.
func wildcardMatch(pattern, s string) bool {
	text, pat := []rune(s), []rune(pattern)

	// reached[i] reports whether the pattern read so far matches text[:i].
	reached := make([]bool, len(text)+1)
	reached[0] = true

	for p := 0; p < len(pat); p++ {
		switch c := pat[p]; c {
		case '*':
			for i := 1; i <= len(text); i++ {
				reached[i] = reached[i] || reached[i-1]
			}
		case '?':
			// Descending, so that reached[i-1] is still the previous step's.
			for i := len(text); i > 0; i-- {
				reached[i] = reached[i] || reached[i-1]
			}
		default:
			if c == '\\' && p+1 < len(pat) && strings.ContainsRune(`*?\`, pat[p+1]) {
				p++
				c = pat[p]
			}

			for i := len(text); i > 0; i-- {
				reached[i] = reached[i-1] && text[i-1] == c
			}

			reached[0] = false
		}
	}

	return reached[len(text)]
}
