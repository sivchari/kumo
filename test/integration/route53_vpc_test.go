//go:build integration

package integration

import (
	"slices"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/route53"
	"github.com/aws/aws-sdk-go-v2/service/route53/types"
	"github.com/sivchari/golden"
)

func testVPC(id string) *types.VPC {
	return &types.VPC{VPCId: aws.String(id), VPCRegion: types.VPCRegionUsEast1}
}

func TestRoute53_PrivateZoneVPCs(t *testing.T) {
	t.Parallel()

	client := newRoute53Client(t)
	ctx := t.Context()

	created, err := client.CreateHostedZone(ctx, &route53.CreateHostedZoneInput{
		Name:            aws.String("zz-vpcs.example"),
		CallerReference: aws.String(uniqueName("zz-vpcs")),
		VPC:             testVPC("vpc-zz-first"),
	})
	if err != nil {
		t.Fatal(err)
	}

	zoneID := aws.ToString(created.HostedZone.Id)
	deleteZoneOnCleanup(t, client, zoneID)

	associate := func(id string, vpc *types.VPC) (*route53.AssociateVPCWithHostedZoneOutput, error) {
		return client.AssociateVPCWithHostedZone(ctx, &route53.AssociateVPCWithHostedZoneInput{
			HostedZoneId: aws.String(id), VPC: vpc, Comment: aws.String("second"),
		})
	}

	associated, err := associate(zoneID, testVPC("vpc-zz-second"))
	if err != nil {
		t.Fatal(err)
	}

	// Associating a VPC again adds nothing.
	if _, err := associate(zoneID, testVPC("vpc-zz-second")); err != nil {
		t.Fatal(err)
	}

	got, err := client.GetHostedZone(ctx, &route53.GetHostedZoneInput{Id: aws.String(zoneID)})
	if err != nil {
		t.Fatal(err)
	}

	// The Terraform AWS provider reads a private zone's name servers this way.
	nameServers, err := client.ListResourceRecordSets(ctx, &route53.ListResourceRecordSetsInput{
		HostedZoneId:    aws.String(zoneID),
		StartRecordName: aws.String("zz-vpcs.example"),
		StartRecordType: types.RRTypeNs,
		MaxItems:        aws.Int32(1),
	})
	if err != nil {
		t.Fatal(err)
	}

	listed, err := client.ListHostedZonesByVPC(ctx, &route53.ListHostedZonesByVPCInput{
		VPCId: aws.String("vpc-zz-second"), VPCRegion: types.VPCRegionUsEast1,
	})
	if err != nil {
		t.Fatal(err)
	}

	disassociate := func(id string) error {
		_, err := client.DisassociateVPCFromHostedZone(ctx, &route53.DisassociateVPCFromHostedZoneInput{
			HostedZoneId: aws.String(zoneID), VPC: testVPC(id),
		})

		return err
	}

	if err := disassociate("vpc-zz-first"); err != nil {
		t.Fatal(err)
	}

	left, err := client.GetHostedZone(ctx, &route53.GetHostedZoneInput{Id: aws.String(zoneID)})
	if err != nil {
		t.Fatal(err)
	}

	create := func(name string, vpc *types.VPC) (string, error) {
		out, err := client.CreateHostedZone(ctx, &route53.CreateHostedZoneInput{
			Name: aws.String(name), CallerReference: aws.String(uniqueName(name)), VPC: vpc,
		})
		if err != nil {
			return "", err
		}

		id := aws.ToString(out.HostedZone.Id)
		deleteZoneOnCleanup(t, client, id)

		return id, nil
	}

	_, conflict := create("zz-vpcs.example", testVPC("vpc-zz-second"))
	_, noRegion := create("zz-vpcs-no-region.example", &types.VPC{VPCId: aws.String("vpc-zz-third")})

	namesake, err := create("zz-vpcs.example", testVPC("vpc-zz-third"))
	if err != nil {
		t.Fatal(err)
	}

	public, err := create("zz-vpcs-public.example", nil)
	if err != nil {
		t.Fatal(err)
	}

	_, associateConflict := associate(namesake, testVPC("vpc-zz-second"))
	_, associatePublic := associate(public, testVPC("vpc-zz-second"))
	_, associateNoRegion := associate(zoneID, &types.VPC{VPCId: aws.String("vpc-zz-third")})

	golden.New(t, golden.WithIgnoreFields("Id", "CallerReference", "SubmittedAt", "Location", "HostedZoneId", "ResultMetadata")).
		Assert(t.Name(), map[string]any{
			"create":                      created,
			"associate":                   associated,
			"get":                         got,
			"listByVPC":                   listed,
			"nameServers":                 nameServers.ResourceRecordSets,
			"after_disassociate":          left.VPCs,
			"refusal_last":                route53RefusalOf(t, disassociate("vpc-zz-second")),
			"refusal_unknown":             route53RefusalOf(t, disassociate("vpc-zz-first")),
			"refusal_conflict":            route53RefusalOf(t, conflict),
			"refusal_no_region":           route53RefusalOf(t, noRegion),
			"refusal_associate_conflict":  route53RefusalOf(t, associateConflict),
			"refusal_associate_public":    route53RefusalOf(t, associatePublic),
			"refusal_associate_no_region": route53RefusalOf(t, associateNoRegion),
		})
}

func TestRoute53_ListHostedZonesByVPC(t *testing.T) {
	t.Parallel()

	client := newRoute53Client(t)
	ctx := t.Context()
	vpc := testVPC("vpc-r53-by-vpc")

	ids := []string{
		bareZoneID(createZone(t, client, "one.r53-by-vpc.example", vpc)),
		bareZoneID(createZone(t, client, "two.r53-by-vpc.example", vpc)),
		bareZoneID(createZone(t, client, "three.r53-by-vpc.example", vpc)),
		bareZoneID(createZone(t, client, "four.r53-by-vpc.example", vpc)),
	}
	// The same VPC ID in another Region is another VPC.
	createZone(t, client, "other.r53-by-vpc.example", &types.VPC{VPCId: vpc.VPCId, VPCRegion: types.VPCRegionUsWest2})

	list := func(t *testing.T, token *string) ([]string, *string) {
		t.Helper()

		out, err := client.ListHostedZonesByVPC(ctx, &route53.ListHostedZonesByVPCInput{
			VPCId: vpc.VPCId, VPCRegion: vpc.VPCRegion, MaxItems: aws.Int32(1), NextToken: token,
		})
		if err != nil {
			t.Fatal(err)
		}

		page := make([]string, 0, len(out.HostedZoneSummaries))
		for _, zone := range out.HostedZoneSummaries {
			if aws.ToString(zone.Owner.OwningAccount) == "" || aws.ToString(zone.Name) == "" {
				t.Errorf("summary of %s has no name or owner", aws.ToString(zone.HostedZoneId))
			}

			page = append(page, aws.ToString(zone.HostedZoneId))
		}

		return page, out.NextToken
	}

	want := slices.Sorted(slices.Values(ids))
	if got := readPages(t, list, nil); !slices.Equal(got, want) {
		t.Errorf("listed = %q, want %q", got, want)
	}

	first, _ := list(t, nil)
	if len(first) != 1 {
		t.Errorf("first page holds %d zones, want 1", len(first))
	}

	_, badToken := client.ListHostedZonesByVPC(ctx, &route53.ListHostedZonesByVPCInput{
		VPCId: vpc.VPCId, VPCRegion: vpc.VPCRegion, NextToken: aws.String("not-a-token"),
	})
	if got := route53RefusalOf(t, badToken); got.Code != "InvalidPaginationToken" {
		t.Errorf("bad token = %+v", got)
	}

	// The token names the zone a page starts at, which may be gone by then.
	outcome := readOnAfterDeletion(t, list, firstOfFollowing, ids, func(id string) error {
		_, err := client.DeleteHostedZone(ctx, &route53.DeleteHostedZoneInput{Id: aws.String(id)})

		return err
	})
	if outcome != (deletionOutcome{}) {
		t.Errorf("reading on after a deletion = %+v", outcome)
	}
}

// The Terraform AWS provider calls GetDNSSEC when it destroys a zone with
// force_destroy, and expects these answers.
func TestRoute53_GetDNSSEC(t *testing.T) {
	t.Parallel()

	client := newRoute53Client(t)
	ctx := t.Context()

	public, err := client.GetDNSSEC(ctx, &route53.GetDNSSECInput{HostedZoneId: aws.String(createZone(t, client, "zz-dnssec.example", nil))})
	if err != nil {
		t.Fatal(err)
	}

	_, private := client.GetDNSSEC(ctx, &route53.GetDNSSECInput{
		HostedZoneId: aws.String(createZone(t, client, "zz-dnssec-private.example", testVPC("vpc-zz-dnssec"))),
	})
	_, unknown := client.GetDNSSEC(ctx, &route53.GetDNSSECInput{HostedZoneId: aws.String("ZZZMISSING")})

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), map[string]any{
		"public":          public,
		"refusal_private": route53RefusalOf(t, private),
		"refusal_unknown": route53RefusalOf(t, unknown),
	})
}
