//go:build integration

package integration

import (
	"slices"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/route53/types"
)

// valuesChange returns a change of a record set with the values and a TTL of
// 300.
func valuesChange(action types.ChangeAction, name string, recordType types.RRType, values ...string) types.Change {
	change := recordChange(action, name, recordType, "")
	change.ResourceRecordSet.ResourceRecords = make([]types.ResourceRecord, len(values))

	for i, value := range values {
		change.ResourceRecordSet.ResourceRecords[i] = types.ResourceRecord{Value: aws.String(value)}
	}

	return change
}

// aliasChange returns a change of an alias record set.
func aliasChange(action types.ChangeAction, name string, recordType types.RRType, target string) types.Change {
	return types.Change{Action: action, ResourceRecordSet: &types.ResourceRecordSet{
		Name: aws.String(name),
		Type: recordType,
		AliasTarget: &types.AliasTarget{
			HostedZoneId: aws.String("Z2FDTNDATAQYW2"), DNSName: aws.String(target),
		},
	}}
}

// A DELETE must name the values the record set has.
func TestRoute53_DeleteNeedsTheRecordSetValues(t *testing.T) {
	t.Parallel()

	const (
		zoneName = "r53-delete.example."
		www      = "www." + zoneName
		cdn      = "cdn." + zoneName
		split    = "split." + zoneName
		target   = "d111111abcdef8.cloudfront.net"
	)

	client := newRoute53Client(t)
	ctx := t.Context()
	zoneID := createZone(t, client, zoneName, nil)

	created := valuesChange(types.ChangeActionCreate, www, types.RRTypeA, "192.0.2.1", "192.0.2.2")
	blue := routedChange(types.ChangeActionCreate, split, types.RRTypeA, "blue", "192.0.2.1", weighted(1))

	if err := changeRecordSets(ctx, client, zoneID, created, blue, aliasChange(types.ChangeActionCreate, cdn, types.RRTypeA, target+".")); err != nil {
		t.Fatal(err)
	}

	before := describeRecordSets(listRecordSets(t, client, zoneID))

	remove := func(values ...string) types.Change {
		return valuesChange(types.ChangeActionDelete, www, types.RRTypeA, values...)
	}
	otherTTL := remove("192.0.2.1", "192.0.2.2")
	otherTTL.ResourceRecordSet.TTL = aws.Int64(60)

	otherAlias := aliasChange(types.ChangeActionDelete, cdn, types.RRTypeA, "other.cloudfront.net.")
	healthEvaluated := aliasChange(types.ChangeActionDelete, cdn, types.RRTypeA, target+".")
	healthEvaluated.ResourceRecordSet.AliasTarget.EvaluateTargetHealth = true

	for name, change := range map[string]types.Change{
		"other TTL":          otherTTL,
		"a value short":      remove("192.0.2.1"),
		"other value":        remove("192.0.2.1", "192.0.2.3"),
		"a value twice":      remove("192.0.2.1", "192.0.2.1"),
		"other weight":       routedChange(types.ChangeActionDelete, split, types.RRTypeA, "blue", "192.0.2.1", weighted(2)),
		"other alias target": otherAlias,
		"other alias health": healthEvaluated,
	} {
		// The refused batch creates nothing either.
		err := changeRecordSets(ctx, client, zoneID, aRecordChange(types.ChangeActionCreate, "new."+zoneName, 60, "192.0.2.1"), change)
		if got := route53RefusalOf(t, err); got.Code != "InvalidChangeBatch" {
			t.Errorf("%s = %+v", name, got)
		}
	}

	if after := describeRecordSets(listRecordSets(t, client, zoneID)); !slices.Equal(after, before) {
		t.Errorf("record sets = %q, want %q", after, before)
	}

	// Neither the order of the values nor the spelling of the alias target
	// matters.
	blue.Action = types.ChangeActionDelete
	if err := changeRecordSets(ctx, client, zoneID,
		remove("192.0.2.2", "192.0.2.1"),
		blue,
		aliasChange(types.ChangeActionDelete, cdn, types.RRTypeA, strings.ToUpper(target)),
	); err != nil {
		t.Fatal(err)
	}

	if count := recordSetCount(t, client, zoneID); count != 2 {
		t.Errorf("count = %d, want 2", count)
	}
}
