//go:build integration

package integration

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/route53/types"
	"github.com/sivchari/golden"
)

// routedChange returns a change of a record set with a routing policy, one
// value and a TTL of 60.
func routedChange(action types.ChangeAction, name string, recordType types.RRType, setIdentifier, value string, policy func(*types.ResourceRecordSet)) types.Change {
	change := recordChange(action, name, recordType, value)
	change.ResourceRecordSet.TTL = aws.Int64(60)

	if setIdentifier != "" {
		change.ResourceRecordSet.SetIdentifier = aws.String(setIdentifier)
	}

	policy(change.ResourceRecordSet)

	return change
}

func geolocation(country, subdivision string) func(*types.ResourceRecordSet) {
	return func(r *types.ResourceRecordSet) {
		r.GeoLocation = &types.GeoLocation{CountryCode: aws.String(country)}
		if subdivision != "" {
			r.GeoLocation.SubdivisionCode = aws.String(subdivision)
		}
	}
}

// The routing settings of a record set are read back as written.
func TestRoute53_GeoAndCIDRRoutingReadBack(t *testing.T) {
	t.Parallel()

	const zoneName = "r53-routing.example."

	client := newRoute53Client(t)
	zoneID := createZone(t, client, zoneName, nil)

	set := func(label string, policy func(*types.ResourceRecordSet)) types.Change {
		return routedChange(types.ChangeActionCreate, label+"."+zoneName, types.RRTypeA, label, "192.0.2.1", policy)
	}
	proximity := func(location types.GeoProximityLocation) func(*types.ResourceRecordSet) {
		return func(r *types.ResourceRecordSet) { r.GeoProximityLocation = &location }
	}
	cidr := func(location string) func(*types.ResourceRecordSet) {
		return func(r *types.ResourceRecordSet) {
			r.CidrRoutingConfig = &types.CidrRoutingConfig{
				CollectionId: aws.String("c8c02a84-1111-2222-3333-000000000000"),
				LocationName: aws.String(location),
			}
		}
	}

	if err := changeRecordSets(t.Context(), client, zoneID,
		set("africa", func(r *types.ResourceRecordSet) {
			r.GeoLocation = &types.GeoLocation{ContinentCode: aws.String("AF")}
		}),
		set("washington", geolocation("US", "WA")),
		set("elsewhere", geolocation("*", "")),
		set("region", proximity(types.GeoProximityLocation{AWSRegion: aws.String("us-east-1"), Bias: aws.Int32(10)})),
		set("place", proximity(types.GeoProximityLocation{
			Coordinates: &types.Coordinates{Latitude: aws.String("35.68"), Longitude: aws.String("139.76")},
			Bias:        aws.Int32(-5),
		})),
		set("local", proximity(types.GeoProximityLocation{LocalZoneGroup: aws.String("us-west-2-lax-1")})),
		set("office", cidr("office")),
		set("other", cidr("*")),
	); err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), listRecordSets(t, client, zoneID)[2:])
}
