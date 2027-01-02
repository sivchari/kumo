//go:build integration

package integration

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/route53"
	"github.com/aws/aws-sdk-go-v2/service/route53/types"
	"github.com/sivchari/golden"
)

func weighted(weight int64) func(*types.ResourceRecordSet) {
	return func(r *types.ResourceRecordSet) { r.Weight = aws.Int64(weight) }
}

func latency(region types.ResourceRecordSetRegion) func(*types.ResourceRecordSet) {
	return func(r *types.ResourceRecordSet) { r.Region = region }
}

func failover(role types.ResourceRecordSetFailover) func(*types.ResourceRecordSet) {
	return func(r *types.ResourceRecordSet) { r.Failover = role }
}

func multivalue(r *types.ResourceRecordSet) { r.MultiValueAnswer = aws.Bool(true) }

// describeRecordSets renders record sets as "name type identifier values".
func describeRecordSets(sets []types.ResourceRecordSet) []string {
	described := make([]string, 0, len(sets))

	for _, rrset := range sets {
		parts := []string{aws.ToString(rrset.Name), string(rrset.Type), aws.ToString(rrset.SetIdentifier)}
		for _, record := range rrset.ResourceRecords {
			parts = append(parts, aws.ToString(record.Value))
		}

		described = append(described, strings.Join(parts, " "))
	}

	return described
}

// Record sets of a name and type are told apart by their set identifiers: each
// is created, replaced and deleted on its own.
func TestRoute53_SetIdentifierIdentifiesARecordSet(t *testing.T) {
	t.Parallel()

	const (
		zoneName = "r53-identifier.example."
		www      = "www." + zoneName
	)

	client := newRoute53Client(t)
	ctx := t.Context()
	zoneID := createZone(t, client, zoneName, nil)

	blue := routedChange(types.ChangeActionCreate, www, types.RRTypeA, "blue", "192.0.2.1", weighted(1))
	green := routedChange(types.ChangeActionCreate, www, types.RRTypeA, "green", "192.0.2.2", weighted(1))

	if err := changeRecordSets(ctx, client, zoneID, blue, green); err != nil {
		t.Fatal(err)
	}

	if got := route53RefusalOf(t, changeRecordSets(ctx, client, zoneID, blue)); got.Code != "InvalidChangeBatch" {
		t.Errorf("second CREATE of blue = %+v", got)
	}

	blue.Action = types.ChangeActionDelete
	if err := changeRecordSets(ctx, client, zoneID,
		routedChange(types.ChangeActionUpsert, www, types.RRTypeA, "green", "192.0.2.9", weighted(5)),
		blue,
	); err != nil {
		t.Fatal(err)
	}

	got := describeRecordSets(listRecordSets(t, client, zoneID)[2:])
	if want := []string{www + " A green 192.0.2.9"}; !slices.Equal(got, want) {
		t.Errorf("record sets = %q, want %q", got, want)
	}

	if count := recordSetCount(t, client, zoneID); count != 3 {
		t.Errorf("count = %d, want 3", count)
	}
}

// A page may end between record sets that differ only in their set identifier,
// and the next one resumes there.
func TestRoute53_ListResourceRecordSetsAcrossSetIdentifiers(t *testing.T) {
	t.Parallel()

	const (
		zoneName = "r53-identifier-pages.example."
		www      = "www." + zoneName
	)

	client := newRoute53Client(t)
	ctx := t.Context()
	zoneID := createZone(t, client, zoneName, nil)

	changes := []types.Change{recordChange(types.ChangeActionCreate, www, types.RRTypeTxt, `"text"`)}
	// Written out of order, so that the listing has to sort them.
	for i, setIdentifier := range []string{"two", "one", "three"} {
		changes = append(changes, routedChange(types.ChangeActionCreate, www, types.RRTypeA, setIdentifier, "192.0.2."+strconv.Itoa(i+1), weighted(1)))
	}

	if err := changeRecordSets(ctx, client, zoneID, changes...); err != nil {
		t.Fatal(err)
	}

	page := func(input route53.ListResourceRecordSetsInput) (map[string]any, *route53.ListResourceRecordSetsOutput) {
		input.HostedZoneId, input.MaxItems = aws.String(zoneID), aws.Int32(2)

		out, err := client.ListResourceRecordSets(ctx, &input)
		if err != nil {
			t.Fatal(err)
		}

		return map[string]any{
			"records":   describeRecordSets(out.ResourceRecordSets),
			"truncated": out.IsTruncated,
			"next": []string{
				aws.ToString(out.NextRecordName), string(out.NextRecordType), aws.ToString(out.NextRecordIdentifier),
			},
		}, out
	}

	var (
		walked []map[string]any
		input  route53.ListResourceRecordSetsInput
	)

	for range len(changes) {
		described, out := page(input)
		walked = append(walked, described)

		if !out.IsTruncated {
			break
		}

		input = route53.ListResourceRecordSetsInput{
			StartRecordName: out.NextRecordName, StartRecordType: out.NextRecordType,
			StartRecordIdentifier: out.NextRecordIdentifier,
		}
	}

	fromThree, _ := page(route53.ListResourceRecordSetsInput{
		StartRecordName: aws.String(www), StartRecordType: types.RRTypeA, StartRecordIdentifier: aws.String("three"),
	})
	// An identifier means nothing without a type: the listing starts at the name.
	withoutType, _ := page(route53.ListResourceRecordSetsInput{
		StartRecordName: aws.String(www), StartRecordIdentifier: aws.String("two"),
	})

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), map[string]any{
		"pages":        walked,
		"from_three":   fromThree,
		"without_type": withoutType,
	})
}

// The record sets of a name and type share one routing policy, and only a
// record set with a routing policy has a set identifier.
func TestRoute53_RoutingPolicyRefusals(t *testing.T) {
	t.Parallel()

	const (
		zoneName = "r53-policies.example."
		simple   = "simple." + zoneName
		split    = "split." + zoneName
		standby  = "standby." + zoneName
		near     = "near." + zoneName
		located  = "located." + zoneName
		free     = "free." + zoneName
	)

	client := newRoute53Client(t)
	ctx := t.Context()
	zoneID := createZone(t, client, zoneName, nil)

	create := func(name, setIdentifier string, policy func(*types.ResourceRecordSet)) types.Change {
		return routedChange(types.ChangeActionCreate, name, types.RRTypeA, setIdentifier, "192.0.2.1", policy)
	}

	if err := changeRecordSets(ctx, client, zoneID,
		aRecordChange(types.ChangeActionCreate, simple, 60, "192.0.2.1"),
		create(split, "a", weighted(1)),
		create(standby, "a", failover(types.ResourceRecordSetFailoverPrimary)),
		create(near, "a", latency(types.ResourceRecordSetRegionUsEast1)),
		create(located, "a", geolocation("US", "WA")),
	); err != nil {
		t.Fatal(err)
	}

	before := describeRecordSets(listRecordSets(t, client, zoneID))

	aliasSet := create(free, "a", multivalue)
	aliasSet.ResourceRecordSet.TTL, aliasSet.ResourceRecordSet.ResourceRecords = nil, nil
	aliasSet.ResourceRecordSet.AliasTarget = &types.AliasTarget{
		HostedZoneId: aws.String("Z2FDTNDATAQYW2"), DNSName: aws.String("d111111abcdef8.cloudfront.net."),
	}

	for _, tt := range []struct {
		name   string
		change types.Change
		code   string
	}{
		{"simple next to weighted", aRecordChange(types.ChangeActionCreate, split, 60, "192.0.2.2"), "InvalidChangeBatch"},
		{"weighted next to simple", create(simple, "b", weighted(1)), "InvalidChangeBatch"},
		{"latency next to weighted", create(split, "b", latency(types.ResourceRecordSetRegionUsEast1)), "InvalidChangeBatch"},
		{"second primary", create(standby, "b", failover(types.ResourceRecordSetFailoverPrimary)), "InvalidChangeBatch"},
		{"region twice", create(near, "b", latency(types.ResourceRecordSetRegionUsEast1)), "InvalidChangeBatch"},
		{"location twice", create(located, "b", geolocation("US", "WA")), "InvalidChangeBatch"},
		{"policy without identifier", create(free, "", weighted(1)), "InvalidInput"},
		{"identifier without policy", create(free, "a", func(*types.ResourceRecordSet) {}), "InvalidInput"},
		{"two policies", create(free, "a", func(r *types.ResourceRecordSet) {
			weighted(1)(r)
			latency(types.ResourceRecordSetRegionUsEast1)(r)
		}), "InvalidInput"},
		{"weighted NS", routedChange(types.ChangeActionCreate, free, types.RRTypeNs, "a", "ns.example.net.", weighted(1)), "InvalidInput"},
		{"multivalue CNAME", routedChange(types.ChangeActionCreate, free, types.RRTypeCname, "a", "example.net.", multivalue), "InvalidInput"},
		{"multivalue alias", aliasSet, "InvalidInput"},
	} {
		if got := route53RefusalOf(t, changeRecordSets(ctx, client, zoneID, tt.change)); got.Code != tt.code {
			t.Errorf("%s = %+v, want %s", tt.name, got, tt.code)
		}
	}

	if after := describeRecordSets(listRecordSets(t, client, zoneID)); !slices.Equal(after, before) {
		t.Errorf("record sets = %q, want %q", after, before)
	}

	// What the batch leaves behind is what counts: a simple record set gives way
	// to weighted ones, a primary gets its secondary, and weighted CNAMEs share
	// a name.
	old := aRecordChange(types.ChangeActionDelete, simple, 60, "192.0.2.1")
	if err := changeRecordSets(ctx, client, zoneID,
		old,
		create(simple, "a", weighted(1)),
		create(standby, "b", failover(types.ResourceRecordSetFailoverSecondary)),
		routedChange(types.ChangeActionCreate, free, types.RRTypeCname, "a", "one.example.net.", weighted(1)),
		routedChange(types.ChangeActionCreate, free, types.RRTypeCname, "b", "two.example.net.", weighted(1)),
	); err != nil {
		t.Fatal(err)
	}
}
