//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/route53"
	"github.com/sivchari/golden"
)

func TestRoute53_ListPagingRefusals(t *testing.T) {
	client := newRoute53Client(t)
	ctx := t.Context()

	zone, err := client.CreateHostedZone(ctx, &route53.CreateHostedZoneInput{
		Name:            aws.String("paging-refusals.example.com"),
		CallerReference: aws.String(uniqueName("paging-refusals")),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteHostedZone(context.Background(), &route53.DeleteHostedZoneInput{Id: zone.HostedZone.Id})
	})

	_, zonesMaxItems := client.ListHostedZones(ctx, &route53.ListHostedZonesInput{MaxItems: aws.Int32(0)})
	_, zonesMarker := client.ListHostedZones(ctx, &route53.ListHostedZonesInput{Marker: aws.String("not-a-zone-id")})
	_, byNameMaxItems := client.ListHostedZonesByName(ctx, &route53.ListHostedZonesByNameInput{MaxItems: aws.Int32(-1)})
	_, byNameZoneIDAlone := client.ListHostedZonesByName(ctx, &route53.ListHostedZonesByNameInput{
		HostedZoneId: zone.HostedZone.Id,
	})
	_, recordSetsMaxItems := client.ListResourceRecordSets(ctx, &route53.ListResourceRecordSetsInput{
		HostedZoneId: zone.HostedZone.Id,
		MaxItems:     aws.Int32(0),
	})

	golden.New(t).Assert(t.Name(), map[string]any{
		"listHostedZonesMaxItems":        pageSizeRefusalOf(t, zonesMaxItems),
		"listHostedZonesMarker":          pageSizeRefusalOf(t, zonesMarker),
		"listHostedZonesByNameMaxItems":  pageSizeRefusalOf(t, byNameMaxItems),
		"listHostedZonesByNameIDAlone":   pageSizeRefusalOf(t, byNameZoneIDAlone),
		"listResourceRecordSetsMaxItems": pageSizeRefusalOf(t, recordSetsMaxItems),
	})
}
