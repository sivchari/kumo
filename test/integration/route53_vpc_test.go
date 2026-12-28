//go:build integration

package integration

import (
	"context"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/route53"
	"github.com/aws/aws-sdk-go-v2/service/route53/types"
	"github.com/sivchari/golden"
)

// deleteZoneOnCleanup deletes the hosted zone when the test ends.
func deleteZoneOnCleanup(t *testing.T, client *route53.Client, id string) {
	t.Helper()

	t.Cleanup(func() {
		_, _ = client.DeleteHostedZone(context.Background(), &route53.DeleteHostedZoneInput{Id: aws.String(id)})
	})
}

func testVPC(id string) *types.VPC {
	return &types.VPC{VPCId: aws.String(id), VPCRegion: types.VPCRegionUsEast1}
}

func TestRoute53_PrivateZoneVPCs(t *testing.T) {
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

	associated, err := client.AssociateVPCWithHostedZone(ctx, &route53.AssociateVPCWithHostedZoneInput{
		HostedZoneId: aws.String(zoneID),
		VPC:          testVPC("vpc-zz-second"),
		Comment:      aws.String("second"),
	})
	if err != nil {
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

	_, conflict := client.CreateHostedZone(ctx, &route53.CreateHostedZoneInput{
		Name:            aws.String("zz-vpcs.example"),
		CallerReference: aws.String(uniqueName("zz-vpcs-again")),
		VPC:             testVPC("vpc-zz-second"),
	})

	golden.New(t, golden.WithIgnoreFields("Id", "CallerReference", "SubmittedAt", "Location", "OwningAccount", "HostedZoneId", "ResultMetadata")).
		Assert(t.Name(), map[string]any{
			"create":           created,
			"associate":        associated,
			"get":              got,
			"listByVPC":        listed,
			"nameServers":      nameServers.ResourceRecordSets,
			"refusal_last":     apiErrorOf(t, disassociate("vpc-zz-second")),
			"refusal_unknown":  apiErrorOf(t, disassociate("vpc-zz-first")),
			"refusal_conflict": apiErrorOf(t, conflict),
		})
}

// The Terraform AWS provider calls GetDNSSEC when it destroys a zone with
// force_destroy, and expects these answers.
func TestRoute53_GetDNSSEC(t *testing.T) {
	client := newRoute53Client(t)
	ctx := t.Context()

	create := func(name string, vpc *types.VPC) string {
		created, err := client.CreateHostedZone(ctx, &route53.CreateHostedZoneInput{
			Name: aws.String(name), CallerReference: aws.String(uniqueName(name)), VPC: vpc,
		})
		if err != nil {
			t.Fatal(err)
		}

		id := aws.ToString(created.HostedZone.Id)
		deleteZoneOnCleanup(t, client, id)

		return id
	}

	public, err := client.GetDNSSEC(ctx, &route53.GetDNSSECInput{HostedZoneId: aws.String(create("zz-dnssec.example", nil))})
	if err != nil {
		t.Fatal(err)
	}

	_, private := client.GetDNSSEC(ctx, &route53.GetDNSSECInput{
		HostedZoneId: aws.String(create("zz-dnssec-private.example", testVPC("vpc-zz-dnssec"))),
	})
	_, unknown := client.GetDNSSEC(ctx, &route53.GetDNSSECInput{HostedZoneId: aws.String("ZZZMISSING")})

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), map[string]any{
		"public":          public,
		"refusal_private": apiErrorOf(t, private),
		"refusal_unknown": apiErrorOf(t, unknown),
	})
}

func TestCLI_Route53_PrivateZoneVPCs(t *testing.T) {
	createOut := runCLI(t, "route53", "create-hosted-zone",
		"--name", "zz-cli-vpcs.example",
		"--caller-reference", uniqueName("zz-cli-vpcs"),
		"--vpc", "VPCRegion=us-east-1,VPCId=vpc-zz-cli-first",
	)
	created, _ := decodeCLIJSON(t, createOut)["HostedZone"].(map[string]any)
	id, _ := created["Id"].(string)

	if id == "" {
		t.Fatalf("create-hosted-zone: no HostedZone.Id in output: %s", createOut)
	}

	deleteZoneOnCleanup(t, newRoute53Client(t), id)

	bare := strings.TrimPrefix(id, "/hostedzone/")
	second := []string{"--hosted-zone-id", bare, "--vpc", `{"VPCRegion":"us-east-1","VPCId":"vpc-zz-cli-second"}`}

	runCLI(t, append([]string{"route53", "associate-vpc-with-hosted-zone"}, second...)...)
	listOut := runCLI(t, "route53", "list-hosted-zones-by-vpc",
		"--vpc-id", "vpc-zz-cli-second", "--vpc-region", "us-east-1", "--max-items", "1")
	runCLI(t, append([]string{"route53", "disassociate-vpc-from-hosted-zone", "--comment", "done"}, second...)...)

	golden.New(t, golden.WithIgnoreFields("HostedZoneId", "OwningAccount", "ResultMetadata")).Assert(t.Name()+"_list", listOut)

	getOut := runCLI(t, "route53", "get-hosted-zone", "--id", bare)
	golden.New(t, golden.WithIgnoreFields("Id", "CallerReference", "ResultMetadata")).Assert(t.Name()+"_get", getOut)
}
