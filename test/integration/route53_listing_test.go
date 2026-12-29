//go:build integration

package integration

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/route53"
	"github.com/aws/aws-sdk-go-v2/service/route53/types"
	"github.com/sivchari/golden"
)

// walkHostedZones reads ListHostedZones one zone a page and returns the zones
// of own in the order listed. Other zones of the server are left out.
func walkHostedZones(t *testing.T, client *route53.Client, input route53.ListHostedZonesInput, own []string) []string {
	t.Helper()

	input.MaxItems = aws.Int32(1)

	var listed []string

	for range 2000 {
		page, err := client.ListHostedZones(t.Context(), &input)
		if err != nil {
			t.Fatal(err)
		}

		if len(page.HostedZones) != 1 || aws.ToInt32(page.MaxItems) != 1 {
			t.Fatalf("page after marker %q: %d zones, MaxItems %d", aws.ToString(input.Marker), len(page.HostedZones), aws.ToInt32(page.MaxItems))
		}

		if got, want := aws.ToString(page.Marker), aws.ToString(input.Marker); got != want {
			t.Errorf("Marker = %q, want %q", got, want)
		}

		if id := aws.ToString(page.HostedZones[0].Id); slices.Contains(own, id) {
			listed = append(listed, id)
		}

		if !page.IsTruncated {
			return listed
		}

		input.Marker = page.NextMarker
	}

	t.Fatal("ListHostedZones did not end")

	return nil
}

func TestRoute53_ListHostedZones(t *testing.T) {
	// Not parallel: a page holds whatever zone comes next on the server.
	client := newRoute53Client(t)
	domain := uniqueName("r53-list") + ".example"

	publicB := createZone(t, client, "b."+domain, nil)
	publicA := createZone(t, client, "a."+domain, nil)
	privateWWW := createZone(t, client, "www.a."+domain, testVPC("vpc-r53-list"))
	publicA2 := createZone(t, client, "a."+domain, nil)
	privateC := createZone(t, client, "c."+domain, testVPC("vpc-r53-list"))
	// Enough zones of one name that an unordered listing rarely looks ordered.
	publicA3 := createZone(t, client, "a."+domain, nil)
	publicA4 := createZone(t, client, "a."+domain, nil)

	all := []string{publicB, publicA, privateWWW, publicA2, privateC, publicA3, publicA4}

	t.Run("by ID", func(t *testing.T) {
		want := slices.Sorted(slices.Values(all))
		if got := walkHostedZones(t, client, route53.ListHostedZonesInput{}, all); !slices.Equal(got, want) {
			t.Errorf("listed = %q, want %q", got, want)
		}
	})

	t.Run("private zones only", func(t *testing.T) {
		input := route53.ListHostedZonesInput{HostedZoneType: types.HostedZoneTypePrivateHostedZone}
		want := slices.Sorted(slices.Values([]string{privateWWW, privateC}))

		if got := walkHostedZones(t, client, input, all); !slices.Equal(got, want) {
			t.Errorf("listed = %q, want %q", got, want)
		}
	})

	t.Run("by name", func(t *testing.T) {
		// Names are ordered with their labels reversed, and the zones of one
		// name by ID.
		sameName := slices.Sorted(slices.Values([]string{publicA, publicA2, publicA3, publicA4}))
		want := append(sameName, privateWWW, publicB, privateC)

		// No zone has this name, so the listing starts at the next one.
		input := &route53.ListHostedZonesByNameInput{DNSName: aws.String(strings.ToUpper(domain)), MaxItems: aws.Int32(1)}

		var got []string

		for range len(want) {
			page, err := client.ListHostedZonesByName(t.Context(), input)
			if err != nil {
				t.Fatal(err)
			}

			if len(page.HostedZones) != 1 || aws.ToInt32(page.MaxItems) != 1 {
				t.Fatalf("page: %d zones, MaxItems %d", len(page.HostedZones), aws.ToInt32(page.MaxItems))
			}

			asked := strings.TrimSuffix(aws.ToString(input.DNSName), ".")
			if echoed := strings.TrimSuffix(aws.ToString(page.DNSName), "."); !strings.EqualFold(echoed, asked) {
				t.Errorf("DNSName = %q, want %q", echoed, asked)
			}

			got = append(got, aws.ToString(page.HostedZones[0].Id))

			if !page.IsTruncated {
				break
			}

			input.DNSName, input.HostedZoneId = page.NextDNSName, page.NextHostedZoneId
		}

		if !slices.Equal(got, want) {
			t.Errorf("listed = %q, want %q", got, want)
		}
	})
}

func TestRoute53_ListHostedZonesPagingAfterDeletion(t *testing.T) {
	// Not parallel: a page holds whatever zone comes next on the server.
	client := newRoute53Client(t)
	ids := make([]string, 0, 8)

	for i := range 8 {
		ids = append(ids, bareZoneID(createZone(t, client, fmt.Sprintf("r53-paging-%d.example", i), nil)))
	}

	outcome := readOnAfterDeletion(t, func(t *testing.T, token *string) ([]string, *string) {
		t.Helper()

		out, err := client.ListHostedZones(t.Context(), &route53.ListHostedZonesInput{MaxItems: aws.Int32(1), Marker: token})
		if err != nil {
			t.Fatal(err)
		}

		page := make([]string, 0, len(out.HostedZones))
		for _, zone := range out.HostedZones {
			page = append(page, bareZoneID(aws.ToString(zone.Id)))
		}

		return page, out.NextMarker
	}, firstOfFollowing, ids, func(id string) error {
		_, err := client.DeleteHostedZone(t.Context(), &route53.DeleteHostedZoneInput{Id: aws.String(id)})

		return err
	})

	golden.New(t).Assert(t.Name(), outcome)
}

// Each listing of zones returns at most 100 of them.
func TestRoute53_HostedZoneListingPageLimit(t *testing.T) {
	// Not parallel: the other listings of zones are small enough for a page.
	client := newRoute53Client(t)
	ctx := t.Context()
	vpc := testVPC("vpc-r53-limit")

	for i := range 101 {
		createZone(t, client, fmt.Sprintf("z%03d.r53-limit.example", i), vpc)
	}

	for _, asked := range []*int32{nil, aws.Int32(1000)} {
		zones, err := client.ListHostedZones(ctx, &route53.ListHostedZonesInput{MaxItems: asked})
		if err != nil {
			t.Fatal(err)
		}

		byName, err := client.ListHostedZonesByName(ctx, &route53.ListHostedZonesByNameInput{MaxItems: asked})
		if err != nil {
			t.Fatal(err)
		}

		byVPC, err := client.ListHostedZonesByVPC(ctx, &route53.ListHostedZonesByVPCInput{
			VPCId: vpc.VPCId, VPCRegion: vpc.VPCRegion, MaxItems: asked,
		})
		if err != nil {
			t.Fatal(err)
		}

		if len(zones.HostedZones) != 100 || !zones.IsTruncated {
			t.Errorf("ListHostedZones(%d): %d zones, truncated %v", aws.ToInt32(asked), len(zones.HostedZones), zones.IsTruncated)
		}

		if len(byName.HostedZones) != 100 || !byName.IsTruncated {
			t.Errorf("ListHostedZonesByName(%d): %d zones, truncated %v", aws.ToInt32(asked), len(byName.HostedZones), byName.IsTruncated)
		}

		if len(byVPC.HostedZoneSummaries) != 100 || byVPC.NextToken == nil {
			t.Errorf("ListHostedZonesByVPC(%d): %d zones, token %v", aws.ToInt32(asked), len(byVPC.HostedZoneSummaries), byVPC.NextToken != nil)
		}
	}
}

func TestRoute53_HostedZoneListingRefusals(t *testing.T) {
	t.Parallel()

	client := newRoute53Client(t)
	ctx := t.Context()

	_, maxItems := client.ListHostedZones(ctx, &route53.ListHostedZonesInput{MaxItems: aws.Int32(0)})
	_, marker := client.ListHostedZones(ctx, &route53.ListHostedZonesInput{Marker: aws.String("not-a-zone-id")})
	_, zoneType := client.ListHostedZones(ctx, &route53.ListHostedZonesInput{HostedZoneType: "PublicHostedZone"})
	_, delegationSet := client.ListHostedZones(ctx, &route53.ListHostedZonesInput{DelegationSetId: aws.String("N1PA6795SAMPLE")})
	_, byNameMaxItems := client.ListHostedZonesByName(ctx, &route53.ListHostedZonesByNameInput{MaxItems: aws.Int32(-1)})
	_, byNameIDAlone := client.ListHostedZonesByName(ctx, &route53.ListHostedZonesByNameInput{HostedZoneId: aws.String("ZZZMISSING")})

	golden.New(t).Assert(t.Name(), map[string]route53Refusal{
		"max_items":         route53RefusalOf(t, maxItems),
		"marker":            route53RefusalOf(t, marker),
		"zone_type":         route53RefusalOf(t, zoneType),
		"delegation_set":    route53RefusalOf(t, delegationSet),
		"by_name_max_items": route53RefusalOf(t, byNameMaxItems),
		"by_name_id_alone":  route53RefusalOf(t, byNameIDAlone),
	})
}
