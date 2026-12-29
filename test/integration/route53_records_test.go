//go:build integration

package integration

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/route53"
	"github.com/aws/aws-sdk-go-v2/service/route53/types"
	"github.com/sivchari/golden"
)

// changeRecordSets sends the changes to the zone as one change batch.
func changeRecordSets(ctx context.Context, client *route53.Client, zoneID string, changes ...types.Change) error {
	_, err := client.ChangeResourceRecordSets(ctx, &route53.ChangeResourceRecordSetsInput{
		HostedZoneId: aws.String(zoneID),
		ChangeBatch:  &types.ChangeBatch{Changes: changes},
	})

	return err
}

// recordChange returns a change of a record set with one value and a TTL of
// 300.
func recordChange(action types.ChangeAction, name string, recordType types.RRType, value string) types.Change {
	return types.Change{Action: action, ResourceRecordSet: &types.ResourceRecordSet{
		Name:            aws.String(name),
		Type:            recordType,
		TTL:             aws.Int64(300),
		ResourceRecords: []types.ResourceRecord{{Value: aws.String(value)}},
	}}
}

// aRecordChange returns a change of an A record set with the given TTL and
// value.
func aRecordChange(action types.ChangeAction, name string, ttl int64, value string) types.Change {
	change := recordChange(action, name, types.RRTypeA, value)
	change.ResourceRecordSet.TTL = aws.Int64(ttl)

	return change
}

// aRecordChanges returns a change with the given action for an A record set of
// each name.
func aRecordChanges(action types.ChangeAction, names []string) []types.Change {
	changes := make([]types.Change, 0, len(names))
	for _, name := range names {
		changes = append(changes, aRecordChange(action, name, 300, "192.0.2.1"))
	}

	return changes
}

// listRecordSets returns the first page of the zone's record sets.
func listRecordSets(t *testing.T, client *route53.Client, zoneID string) []types.ResourceRecordSet {
	t.Helper()

	listed, err := client.ListResourceRecordSets(t.Context(), &route53.ListResourceRecordSetsInput{HostedZoneId: aws.String(zoneID)})
	if err != nil {
		t.Fatal(err)
	}

	return listed.ResourceRecordSets
}

// recordSetKeys renders record sets in order as "name type".
func recordSetKeys(sets []types.ResourceRecordSet) []string {
	keys := make([]string, 0, len(sets))
	for _, rrset := range sets {
		keys = append(keys, aws.ToString(rrset.Name)+" "+string(rrset.Type))
	}

	return keys
}

func recordSetCount(t *testing.T, client *route53.Client, zoneID string) int64 {
	t.Helper()

	zone, err := client.GetHostedZone(t.Context(), &route53.GetHostedZoneInput{Id: aws.String(zoneID)})
	if err != nil {
		t.Fatal(err)
	}

	return aws.ToInt64(zone.HostedZone.ResourceRecordSetCount)
}

// Every field of a record set is read back as written, next to the NS and SOA
// records the zone has from the start.
func TestRoute53_RecordSetsReadBack(t *testing.T) {
	t.Parallel()

	client := newRoute53Client(t)
	ctx := t.Context()
	zoneID := createZone(t, client, "r53-records.example", nil)

	set := func(label string, recordType types.RRType, fill func(*types.ResourceRecordSet)) types.Change {
		rrset := &types.ResourceRecordSet{Name: aws.String(label + ".r53-records.example."), Type: recordType}
		fill(rrset)

		return types.Change{Action: types.ChangeActionCreate, ResourceRecordSet: rrset}
	}
	values := func(rrset *types.ResourceRecordSet, addresses ...string) {
		rrset.TTL = aws.Int64(60)
		for _, address := range addresses {
			rrset.ResourceRecords = append(rrset.ResourceRecords, types.ResourceRecord{Value: aws.String(address)})
		}
	}

	out, err := client.ChangeResourceRecordSets(ctx, &route53.ChangeResourceRecordSetsInput{
		HostedZoneId: aws.String(zoneID),
		ChangeBatch: &types.ChangeBatch{Comment: aws.String("every field"), Changes: []types.Change{
			set("plain", types.RRTypeA, func(r *types.ResourceRecordSet) { values(r, "192.0.2.1", "192.0.2.2") }),
			set("alias", types.RRTypeA, func(r *types.ResourceRecordSet) {
				r.AliasTarget = &types.AliasTarget{
					HostedZoneId:         aws.String("Z2FDTNDATAQYW2"),
					DNSName:              aws.String("d111111abcdef8.cloudfront.net."),
					EvaluateTargetHealth: true,
				}
			}),
			set("weighted", types.RRTypeA, func(r *types.ResourceRecordSet) {
				values(r, "192.0.2.3")
				r.SetIdentifier, r.Weight = aws.String("blue"), aws.Int64(0)
			}),
			set("latency", types.RRTypeA, func(r *types.ResourceRecordSet) {
				values(r, "192.0.2.4")
				r.SetIdentifier, r.Region = aws.String("tokyo"), types.ResourceRecordSetRegionApNortheast1
			}),
			set("failover", types.RRTypeA, func(r *types.ResourceRecordSet) {
				values(r, "192.0.2.5")
				r.SetIdentifier, r.Failover = aws.String("main"), types.ResourceRecordSetFailoverPrimary
				r.HealthCheckId = aws.String("abcdef11-2222-3333-4444-555555fedcba")
			}),
			set("multivalue", types.RRTypeA, func(r *types.ResourceRecordSet) {
				values(r, "192.0.2.6")
				r.SetIdentifier, r.MultiValueAnswer = aws.String("one"), aws.Bool(true)
			}),
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	change, err := client.GetChange(ctx, &route53.GetChangeInput{Id: out.ChangeInfo.Id})
	if err != nil {
		t.Fatal(err)
	}

	// golden ignores the order of arrays by default; the listing order is part
	// of what is read back.
	golden.New(t, golden.WithIgnoreOrder(false), golden.WithIgnoreFields("Id", "SubmittedAt", "ResultMetadata")).
		Assert(t.Name(), map[string]any{
			"change":     out,
			"get_change": change,
			"count":      recordSetCount(t, client, zoneID),
			"records":    listRecordSets(t, client, zoneID),
		})

	// A page that stops in front of a routed record set names its identifier.
	page, err := client.ListResourceRecordSets(ctx, &route53.ListResourceRecordSetsInput{
		HostedZoneId: aws.String(zoneID), MaxItems: aws.Int32(1),
		StartRecordName: aws.String("plain.r53-records.example."), StartRecordType: types.RRTypeA,
	})
	if err != nil {
		t.Fatal(err)
	}

	if got := aws.ToString(page.NextRecordIdentifier); got != "blue" {
		t.Errorf("NextRecordIdentifier = %q, want blue", got)
	}

	// An identifier without a type is ignored.
	if _, err := client.ListResourceRecordSets(ctx, &route53.ListResourceRecordSetsInput{
		HostedZoneId: aws.String(zoneID), StartRecordName: aws.String("weighted.r53-records.example."),
		StartRecordIdentifier: aws.String("blue"),
	}); err != nil {
		t.Errorf("identifier without a type: %v", err)
	}
}

// A name is the same record set however it is spelled, and each type of a name
// is a record set of its own.
func TestRoute53_RecordNames(t *testing.T) {
	t.Parallel()

	client := newRoute53Client(t)
	ctx := t.Context()
	zoneID := createZone(t, client, "r53-names.example", nil)

	apply := func(changes ...types.Change) {
		t.Helper()

		if err := changeRecordSets(ctx, client, zoneID, changes...); err != nil {
			t.Fatal(err)
		}
	}

	apply(aRecordChange(types.ChangeActionCreate, "WWW.R53-Names.Example", 300, "192.0.2.1"))
	apply(recordChange(types.ChangeActionCreate, "www.r53-names.example", types.RRTypeTxt, `"text"`))

	duplicate := changeRecordSets(ctx, client, zoneID, aRecordChange(types.ChangeActionCreate, "www.r53-names.example.", 300, "192.0.2.1"))

	// UPSERT replaces the record set of any spelling, or creates it.
	apply(
		aRecordChange(types.ChangeActionUpsert, "Www.r53-names.example.", 600, "192.0.2.2"),
		aRecordChange(types.ChangeActionUpsert, "new.r53-names.example", 300, "192.0.2.3"),
	)

	upserted := listRecordSets(t, client, zoneID)[2:]

	apply(aRecordChange(types.ChangeActionDelete, "wWw.R53-NAMES.example.", 600, "192.0.2.2"))

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), map[string]any{
		"refusal_duplicate": route53RefusalOf(t, duplicate),
		"upserted":          upserted,
		"deleted":           recordSetKeys(listRecordSets(t, client, zoneID)),
	})
}

// A refused batch changes nothing, even when a change before the refused one
// would succeed on its own.
func TestRoute53_ChangeBatchRefusals(t *testing.T) {
	t.Parallel()

	client := newRoute53Client(t)
	ctx := t.Context()
	zoneID := createZone(t, client, "r53-batch.example", nil)

	const (
		zoneName = "r53-batch.example."
		www      = "www." + zoneName
		api      = "api." + zoneName
	)

	if err := changeRecordSets(ctx, client, zoneID, aRecordChanges(types.ChangeActionCreate, []string{www, api})...); err != nil {
		t.Fatal(err)
	}

	deleteWWW := aRecordChange(types.ChangeActionDelete, www, 300, "192.0.2.1")
	upsertWWW := aRecordChange(types.ChangeActionUpsert, www, 300, "192.0.2.2")
	createAPI := aRecordChange(types.ChangeActionCreate, api, 300, "192.0.2.1")
	unlisted := func(action types.ChangeAction) types.Change {
		return recordChange(action, "unlisted."+zoneName, "FOO", "192.0.2.1")
	}
	// The zone's NS and SOA records are listed first. They are named as they
	// are, so that only their being the zone's own refuses their deletion.
	current := listRecordSets(t, client, zoneID)
	apex := func(i int) types.Change {
		return types.Change{Action: types.ChangeActionDelete, ResourceRecordSet: &current[i]}
	}

	refusals := map[string]route53Refusal{}
	for name, changes := range map[string][]types.Change{
		"duplicate_after_delete": {deleteWWW, createAPI},
		"duplicate_after_upsert": {upsertWWW, createAPI},
		"delete_missing":         {deleteWWW, aRecordChange(types.ChangeActionDelete, "none."+zoneName, 300, "192.0.2.1")},
		"create_unlisted_type":   {deleteWWW, unlisted(types.ChangeActionCreate)},
		"upsert_unlisted_type":   {deleteWWW, unlisted(types.ChangeActionUpsert)},
		"unknown_action":         {deleteWWW, aRecordChange("REPLACE", api, 300, "192.0.2.1")},
		"no_changes":             {},
		"delete_apex_ns":         {deleteWWW, apex(0)},
		"delete_apex_soa":        {deleteWWW, apex(1)},
	} {
		refusals[name] = route53RefusalOf(t, changeRecordSets(ctx, client, zoneID, changes...))
	}

	refusals["unknown_zone"] = route53RefusalOf(t, changeRecordSets(ctx, client, "ZZZMISSING", createAPI))

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), map[string]any{
		"refusals": refusals,
		"records":  listRecordSets(t, client, zoneID)[2:],
		"count":    recordSetCount(t, client, zoneID),
	})
}

// A zone keeps its own NS and SOA records, and a delegation keeps the zone from
// being deleted.
func TestRoute53_ApexRecords(t *testing.T) {
	t.Parallel()

	client := newRoute53Client(t)
	ctx := t.Context()
	zoneID := createZone(t, client, "r53-apex.example", nil)

	// One batch may replace the zone's NS record.
	current := listRecordSets(t, client, zoneID)[0]
	if err := changeRecordSets(ctx, client, zoneID,
		types.Change{Action: types.ChangeActionDelete, ResourceRecordSet: &current},
		recordChange(types.ChangeActionCreate, "r53-apex.example", types.RRTypeNs, "ns.example.net."),
	); err != nil {
		t.Fatal(err)
	}

	delegation := recordChange(types.ChangeActionCreate, "sub.r53-apex.example", types.RRTypeNs, "ns.example.net.")
	if err := changeRecordSets(ctx, client, zoneID, delegation); err != nil {
		t.Fatal(err)
	}

	_, deleteZone := client.DeleteHostedZone(ctx, &route53.DeleteHostedZoneInput{Id: aws.String(zoneID)})
	if got := route53RefusalOf(t, deleteZone); got.Code != "HostedZoneNotEmpty" {
		t.Errorf("delete of a zone with a delegation = %+v", got)
	}
}

func TestRoute53_ListResourceRecordSetsOrder(t *testing.T) {
	t.Parallel()

	const zoneName = "r53-order.example."

	client := newRoute53Client(t)
	ctx := t.Context()
	zoneID := createZone(t, client, zoneName, nil)

	// Names are ordered with their labels reversed: a character before "." in
	// ASCII makes a longer label sort first, an escape stands for its
	// character, an escaped dot does not end a label, and bytes above ASCII
	// stay apart.
	labels := []string{"www", "www!1", "www-1", "a.b", "b", "api", "1", `\052`, `a\056b`, "b.a", `\200`, `\201`}

	changes := make([]types.Change, 0, len(labels)+1)
	for _, label := range labels {
		changes = append(changes, aRecordChange(types.ChangeActionCreate, label+"."+zoneName, 300, "192.0.2.1"))
	}

	changes = append(changes, recordChange(types.ChangeActionCreate, "b."+zoneName, types.RRTypeTxt, `"text"`))
	if err := changeRecordSets(ctx, client, zoneID, changes...); err != nil {
		t.Fatal(err)
	}

	all := recordSetKeys(listRecordSets(t, client, zoneID))

	// Reading one record set a page lists the same in the same order.
	input := &route53.ListResourceRecordSetsInput{HostedZoneId: aws.String(zoneID), MaxItems: aws.Int32(1)}

	var paged []string

	for range len(all) + 1 {
		page, err := client.ListResourceRecordSets(ctx, input)
		if err != nil {
			t.Fatal(err)
		}

		if aws.ToInt32(page.MaxItems) != 1 {
			t.Errorf("MaxItems = %d, want 1", aws.ToInt32(page.MaxItems))
		}

		paged = append(paged, recordSetKeys(page.ResourceRecordSets)...)

		if !page.IsTruncated {
			break
		}

		input.StartRecordName, input.StartRecordType = page.NextRecordName, page.NextRecordType
	}

	if !slices.Equal(paged, all) {
		t.Errorf("paged = %q, want %q", paged, all)
	}

	startAt := func(name string, recordType types.RRType) []string {
		out, err := client.ListResourceRecordSets(ctx, &route53.ListResourceRecordSetsInput{
			HostedZoneId: aws.String(zoneID), StartRecordName: aws.String(name), StartRecordType: recordType,
			MaxItems: aws.Int32(2),
		})
		if err != nil {
			t.Fatal(err)
		}

		return recordSetKeys(out.ResourceRecordSets)
	}

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), map[string]any{
		"all":                all,
		"from_missing_name":  startAt("c."+zoneName, ""),
		"from_type":          startAt("b."+zoneName, types.RRTypeMx),
		"from_other_case":    startAt("B.R53-ORDER.example", types.RRTypeTxt),
		"from_high_byte":     startAt(`\201.`+zoneName, ""),
		"from_past_the_last": startAt(`\377.`+zoneName, ""),
	})
}

// A listing can start at each type the SDK knows.
func TestRoute53_ListResourceRecordSetsTypes(t *testing.T) {
	t.Parallel()

	client := newRoute53Client(t)
	zoneID := createZone(t, client, "r53-types.example", nil)

	for _, recordType := range types.RRType("").Values() {
		if _, err := client.ListResourceRecordSets(t.Context(), &route53.ListResourceRecordSetsInput{
			HostedZoneId: aws.String(zoneID), StartRecordName: aws.String("r53-types.example"), StartRecordType: recordType,
		}); err != nil {
			t.Errorf("%s: %v", recordType, err)
		}
	}
}

// A page holds at most 300 record sets, and MaxItems echoes what was asked
// for.
func TestRoute53_ListResourceRecordSetsPageLimit(t *testing.T) {
	t.Parallel()

	const zoneName = "r53-limit-records.example."

	client := newRoute53Client(t)
	ctx := t.Context()
	zoneID := createZone(t, client, zoneName, nil)

	// The zone's NS and SOA records come first.
	want := []string{zoneName + " NS", zoneName + " SOA"}
	names := make([]string, 0, 299)

	for i := range 299 {
		names = append(names, fmt.Sprintf("r%03d.%s", i, zoneName))
		want = append(want, names[i]+" A")
	}

	if err := changeRecordSets(ctx, client, zoneID, aRecordChanges(types.ChangeActionCreate, names)...); err != nil {
		t.Fatal(err)
	}

	for _, tt := range []struct {
		asked  *int32
		echoed int32
	}{{nil, 300}, {aws.Int32(1000), 1000}} {
		page, err := client.ListResourceRecordSets(ctx, &route53.ListResourceRecordSetsInput{HostedZoneId: aws.String(zoneID), MaxItems: tt.asked})
		if err != nil {
			t.Fatal(err)
		}

		if got := recordSetKeys(page.ResourceRecordSets); !slices.Equal(got, want[:300]) {
			t.Errorf("MaxItems %d: %d record sets, want the first 300", tt.echoed, len(got))
		}

		if !page.IsTruncated || aws.ToString(page.NextRecordName)+" "+string(page.NextRecordType) != want[300] {
			t.Errorf("MaxItems %d: truncated %v, next %q", tt.echoed, page.IsTruncated, aws.ToString(page.NextRecordName))
		}

		if got := aws.ToInt32(page.MaxItems); got != tt.echoed {
			t.Errorf("MaxItems = %d, want %d", got, tt.echoed)
		}
	}
}

func TestRoute53_ListResourceRecordSetsRefusals(t *testing.T) {
	t.Parallel()

	client := newRoute53Client(t)
	zoneID := createZone(t, client, "r53-list-refusals.example", nil)

	refusal := func(input route53.ListResourceRecordSetsInput) route53Refusal {
		if input.HostedZoneId == nil {
			input.HostedZoneId = aws.String(zoneID)
		}

		_, err := client.ListResourceRecordSets(t.Context(), &input)

		return route53RefusalOf(t, err)
	}
	name := aws.String("r53-list-refusals.example")

	golden.New(t).Assert(t.Name(), map[string]route53Refusal{
		"max_items":         refusal(route53.ListResourceRecordSetsInput{MaxItems: aws.Int32(0)}),
		"type_without_name": refusal(route53.ListResourceRecordSetsInput{StartRecordType: types.RRTypeA}),
		"unlisted_type":     refusal(route53.ListResourceRecordSetsInput{StartRecordName: name, StartRecordType: "FOO"}),
		"lower_case_type":   refusal(route53.ListResourceRecordSetsInput{StartRecordName: name, StartRecordType: "a"}),
		"unknown_zone":      refusal(route53.ListResourceRecordSetsInput{HostedZoneId: aws.String("ZZZMISSING")}),
	})
}
