//go:build integration

package integration

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/route53"
	"github.com/aws/aws-sdk-go-v2/service/route53/types"
	"github.com/sivchari/golden"
)

// createFilterZone creates a hosted zone, deletes it when the test ends and
// returns its ID.
func createFilterZone(t *testing.T, client *route53.Client, input *route53.CreateHostedZoneInput) *string {
	t.Helper()

	input.CallerReference = aws.String(t.Name() + aws.ToString(input.Name))

	out, err := client.CreateHostedZone(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteHostedZone(context.Background(), &route53.DeleteHostedZoneInput{Id: out.HostedZone.Id})
	})

	return out.HostedZone.Id
}

// privateZonesUnder returns the names, among those of the domain, that the
// private listing has. Zones of other tests are left out.
func privateZonesUnder(t *testing.T, client *route53.Client, domain string) []string {
	t.Helper()

	var names []string

	input := &route53.ListHostedZonesInput{HostedZoneType: types.HostedZoneTypePrivateHostedZone}

	for {
		out, err := client.ListHostedZones(t.Context(), input)
		if err != nil {
			t.Fatal(err)
		}

		for _, zone := range out.HostedZones {
			if name := aws.ToString(zone.Name); strings.HasSuffix(name, domain) {
				names = append(names, name)
			}
		}

		if !out.IsTruncated {
			slices.Sort(names)

			return names
		}

		input.Marker = out.NextMarker
	}
}

func TestRoute53_ListHostedZones_Filters(t *testing.T) {
	client := newRoute53Client(t)
	ctx := t.Context()

	const domain = "zz-type.example."

	createFilterZone(t, client, &route53.CreateHostedZoneInput{Name: aws.String("public." + domain)})
	createFilterZone(t, client, &route53.CreateHostedZoneInput{
		Name:             aws.String("private." + domain),
		HostedZoneConfig: &types.HostedZoneConfig{PrivateZone: true},
	})

	vpcZone := createFilterZone(t, client, &route53.CreateHostedZoneInput{
		Name: aws.String("vpc." + domain),
		VPC:  &types.VPC{VPCId: aws.String("vpc-zz-type"), VPCRegion: types.VPCRegionUsEast1},
	})

	records, err := client.ListResourceRecordSets(ctx, &route53.ListResourceRecordSetsInput{HostedZoneId: vpcZone})
	if err != nil {
		t.Fatal(err)
	}

	_, typeErr := client.ListHostedZones(ctx, &route53.ListHostedZonesInput{HostedZoneType: "PublicHostedZone"})
	_, setErr := client.ListHostedZones(ctx, &route53.ListHostedZonesInput{DelegationSetId: aws.String("N1PA6795SAMMPLE")})

	golden.New(t).Assert(t.Name(), map[string]any{
		"private":                privateZonesUnder(t, client, domain),
		"vpc_zone_records":       records.ResourceRecordSets,
		"refusal_type":           apiErrorOf(t, typeErr),
		"refusal_delegation_set": apiErrorOf(t, setErr),
	})
}
