//go:build integration

package integration

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/route53/types"
)

// addresses returns n IPv4 addresses.
func addresses(n int) []string {
	values := make([]string, n)
	for i := range values {
		values[i] = "10.0." + strconv.Itoa(i/250) + "." + strconv.Itoa(i%250+1)
	}

	return values
}

// Route 53 refuses a record set it cannot serve.
func TestRoute53_RecordSetRefusals(t *testing.T) {
	t.Parallel()

	const (
		zoneName = "r53-refused.example."
		www      = "www." + zoneName
		taken    = "taken." + zoneName
		alone    = "alone." + zoneName
		target   = "d111111abcdef8.cloudfront.net."
	)

	client := newRoute53Client(t)
	ctx := t.Context()
	zoneID := createZone(t, client, zoneName, nil)

	if err := changeRecordSets(ctx, client, zoneID,
		aRecordChange(types.ChangeActionCreate, taken, 300, "192.0.2.1"),
		recordChange(types.ChangeActionCreate, alone, types.RRTypeCname, "example.net."),
	); err != nil {
		t.Fatal(err)
	}

	before := describeRecordSets(listRecordSets(t, client, zoneID))

	create := func(name string, recordType types.RRType, values ...string) types.Change {
		return valuesChange(types.ChangeActionCreate, name, recordType, values...)
	}
	with := func(change types.Change, edit func(*types.ResourceRecordSet)) types.Change {
		edit(change.ResourceRecordSet)

		return change
	}
	bare := func(edit func(*types.ResourceRecordSet)) types.Change {
		return with(types.Change{
			Action:            types.ChangeActionCreate,
			ResourceRecordSet: &types.ResourceRecordSet{Name: aws.String(www), Type: types.RRTypeA},
		}, edit)
	}
	alias := func(edit func(*types.ResourceRecordSet)) types.Change {
		return with(aliasChange(types.ChangeActionCreate, www, types.RRTypeA, target), edit)
	}
	record := []types.ResourceRecord{{Value: aws.String("192.0.2.1")}}

	for _, tt := range []struct {
		name   string
		change types.Change
		code   string
	}{
		{"another zone", create("www.r53-other.example.", types.RRTypeA, "192.0.2.1"), "InvalidChangeBatch"},
		{"a name ending like the zone", create("www-"+zoneName, types.RRTypeA, "192.0.2.1"), "InvalidChangeBatch"},
		{"nothing to answer", bare(func(*types.ResourceRecordSet) {}), "InvalidInput"},
		{"TTL without values", bare(func(r *types.ResourceRecordSet) { r.TTL = aws.Int64(60) }), "InvalidInput"},
		{"values without TTL", bare(func(r *types.ResourceRecordSet) { r.ResourceRecords = record }), "InvalidInput"},
		{"alias with TTL", alias(func(r *types.ResourceRecordSet) { r.TTL = aws.Int64(60) }), "InvalidInput"},
		{"alias with values", alias(func(r *types.ResourceRecordSet) { r.ResourceRecords = record }), "InvalidInput"},
		{"a name as A value", create(www, types.RRTypeA, "192.0.2.1", "example.net."), "InvalidChangeBatch"},
		{"IPv6 as A value", create(www, types.RRTypeA, "2001:db8::1"), "InvalidChangeBatch"},
		{"IPv4 as AAAA value", create(www, types.RRTypeAaaa, "192.0.2.1"), "InvalidChangeBatch"},
		{"CNAME at the apex", create(zoneName, types.RRTypeCname, "example.net."), "InvalidChangeBatch"},
		{"alias CNAME at the apex", aliasChange(types.ChangeActionCreate, zoneName, types.RRTypeCname, www), "InvalidChangeBatch"},
		{"CNAME next to A", create(taken, types.RRTypeCname, "example.net."), "InvalidChangeBatch"},
		{"TXT next to CNAME", create(alone, types.RRTypeTxt, `"text"`), "InvalidChangeBatch"},
	} {
		if got := route53RefusalOf(t, changeRecordSets(ctx, client, zoneID, tt.change)); got.Code != tt.code {
			t.Errorf("%s = %+v, want %s", tt.name, got, tt.code)
		}
	}

	if after := describeRecordSets(listRecordSets(t, client, zoneID)); !slices.Equal(after, before) {
		t.Errorf("record sets = %q, want %q", after, before)
	}

	// A CNAME gives way to another type within one batch.
	if err := changeRecordSets(ctx, client, zoneID,
		recordChange(types.ChangeActionDelete, alone, types.RRTypeCname, "example.net."),
		aRecordChange(types.ChangeActionCreate, alone, 300, "192.0.2.1"),
		create(www, types.RRTypeAaaa, "2001:db8::1"),
	); err != nil {
		t.Fatal(err)
	}
}

// The limits of a change request and of a record set.
func TestRoute53_ChangeLimits(t *testing.T) {
	t.Parallel()

	const zoneName = "r53-change-limits.example."

	client := newRoute53Client(t)
	ctx := t.Context()
	zoneID := createZone(t, client, zoneName, nil)

	set := func(label string, n int) types.Change {
		return valuesChange(types.ChangeActionCreate, label+"."+zoneName, types.RRTypeA, addresses(n)...)
	}
	upsert := func(change types.Change) types.Change {
		change.Action = types.ChangeActionUpsert

		return change
	}
	// Each of these values is 256 characters with its quotes.
	text := func(n int, more ...string) types.Change {
		values := slices.Repeat([]string{`"` + strings.Repeat("x", 254) + `"`}, n)

		return valuesChange(types.ChangeActionCreate, "text."+zoneName, types.RRTypeTxt, append(values, more...)...)
	}
	group := func(n int, policy func(*types.ResourceRecordSet)) []types.Change {
		changes := make([]types.Change, n)
		for i := range changes {
			changes[i] = routedChange(types.ChangeActionCreate, "group."+zoneName, types.RRTypeA, strconv.Itoa(i), "192.0.2.1", policy)
		}

		return changes
	}
	nearby := func(r *types.ResourceRecordSet) {
		r.GeoProximityLocation = &types.GeoProximityLocation{AWSRegion: aws.String("us-east-1")}
	}
	full := []types.Change{set("first", 400), set("second", 400), set("third", 200)}

	for _, tt := range []struct {
		name    string
		changes []types.Change
	}{
		{"401 values in a record set", []types.Change{set("first", 401)}},
		{"1001 records with the alias", append(slices.Clone(full), aliasChange(types.ChangeActionCreate, "cdn."+zoneName, types.RRTypeA, "d111111abcdef8.cloudfront.net."))},
		{"UPSERT counts its records twice", []types.Change{upsert(set("first", 400)), upsert(set("second", 101))}},
		{"32002 characters", []types.Change{text(125, `""`)}},
		{"UPSERT counts its characters twice", []types.Change{upsert(text(63))}},
		{"101 weighted record sets", group(101, weighted(1))},
		{"31 geoproximity record sets", group(31, nearby)},
	} {
		if got := route53RefusalOf(t, changeRecordSets(ctx, client, zoneID, tt.changes...)); got.Code != "InvalidChangeBatch" {
			t.Errorf("%s = %+v", tt.name, got)
		}
	}

	if count := recordSetCount(t, client, zoneID); count != 2 {
		t.Errorf("count = %d, want 2", count)
	}

	// Each limit itself is allowed. The record sets are deleted again, since one
	// batch cannot name those of every limit.
	for name, changes := range map[string][]types.Change{
		"1000 records":             full,
		"32000 characters":         {text(125)},
		"100 weighted record sets": group(100, weighted(1)),
	} {
		if err := changeRecordSets(ctx, client, zoneID, changes...); err != nil {
			t.Errorf("%s: %v", name, err)

			continue
		}

		for i := range changes {
			changes[i].Action = types.ChangeActionDelete
		}

		if err := changeRecordSets(ctx, client, zoneID, changes...); err != nil {
			t.Errorf("delete of %s: %v", name, err)
		}
	}
}
