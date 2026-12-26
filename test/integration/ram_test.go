//go:build integration

package integration

import (
	"context"
	"errors"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ram"
	"github.com/aws/aws-sdk-go-v2/service/ram/types"
	"github.com/aws/smithy-go"
	"github.com/sivchari/golden"
)

const (
	ramSubnetARN         = "arn:aws:ec2:us-east-1:000000000000:subnet/subnet-ram00000000000001"
	ramParameterARN      = "arn:aws:ssm:us-east-1:000000000000:parameter/ram-test"
	ramExternalAccount   = "111111111111"
	ramOUARN             = "arn:aws:organizations::000000000000:ou/o-ramexample/ou-root-ramexample"
	ramReadOnlyParameter = "arn:aws:ram::aws:permission/AWSRAMDefaultPermissionSSMParameterReadOnly"
	ramParameterHistory  = "arn:aws:ram::aws:permission/AWSRAMPermissionSSMParameterReadOnlyWithHistory"
)

func newRAMClient(t *testing.T) *ram.Client {
	t.Helper()

	return ram.NewFromConfig(awsConfig(t), func(o *ram.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
	})
}

// ramGolden ignores what differs between runs.
func ramGolden(t *testing.T) *golden.Golden {
	t.Helper()

	return golden.New(t, golden.WithIgnoreFields(
		"ResourceShareArn", "CreationTime", "LastUpdatedTime", "ClientToken", "NextToken", "ResultMetadata",
	))
}

// createRAMShare creates a resource share and deletes it after the test.
func createRAMShare(t *testing.T, client *ram.Client, input *ram.CreateResourceShareInput) string {
	t.Helper()

	out, err := client.CreateResourceShare(t.Context(), input)
	if err != nil {
		t.Fatalf("CreateResourceShare: %v", err)
	}

	arn := aws.ToString(out.ResourceShare.ResourceShareArn)

	t.Cleanup(func() {
		_, _ = client.DeleteResourceShare(context.Background(), &ram.DeleteResourceShareInput{
			ResourceShareArn: aws.String(arn),
		})
	})

	return arn
}

// ramErrorCode returns the code of err, which must be a RAM API error.
func ramErrorCode(t *testing.T, err error) string {
	t.Helper()

	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected an API error, got %v", err)
	}

	return apiErr.ErrorCode()
}

func TestRAM_ResourceShareLifecycle(t *testing.T) {
	client := newRAMClient(t)
	ctx := t.Context()

	input := &ram.CreateResourceShareInput{
		Name:        aws.String("test-ram-lifecycle"),
		ClientToken: aws.String(uniqueName("token")),
		Tags:        []types.Tag{{Key: aws.String("env"), Value: aws.String("test")}},
		ResourceShareConfiguration: &types.ResourceShareConfiguration{
			RetainSharingOnAccountLeaveOrganization: aws.Bool(true),
		},
	}

	created, err := client.CreateResourceShare(ctx, input)
	if err != nil {
		t.Fatalf("CreateResourceShare: %v", err)
	}

	ramGolden(t).Assert(t.Name()+"_create", created)

	arn := created.ResourceShare.ResourceShareArn

	replayed, err := client.CreateResourceShare(ctx, input)
	if err != nil {
		t.Fatalf("CreateResourceShare replay: %v", err)
	}

	if got := aws.ToString(replayed.ResourceShare.ResourceShareArn); got != aws.ToString(arn) {
		t.Errorf("replay with the same client token created %s, want %s", got, aws.ToString(arn))
	}

	input.Name = aws.String("test-ram-lifecycle-other")

	_, err = client.CreateResourceShare(ctx, input)

	var mismatch *types.IdempotentParameterMismatchException
	if !errors.As(err, &mismatch) {
		t.Errorf("reused client token: got %v", err)
	}

	updated, err := client.UpdateResourceShare(ctx, &ram.UpdateResourceShareInput{
		ResourceShareArn:        arn,
		Name:                    aws.String("test-ram-lifecycle-renamed"),
		AllowExternalPrincipals: aws.Bool(false),
	})
	if err != nil {
		t.Fatalf("UpdateResourceShare: %v", err)
	}

	ramGolden(t).Assert(t.Name()+"_update", updated)

	deleted, err := client.DeleteResourceShare(ctx, &ram.DeleteResourceShareInput{ResourceShareArn: arn})
	if err != nil {
		t.Fatalf("DeleteResourceShare: %v", err)
	}

	ramGolden(t).Assert(t.Name()+"_delete", deleted)

	got, err := client.GetResourceShares(ctx, &ram.GetResourceSharesInput{
		ResourceOwner:     types.ResourceOwnerSelf,
		ResourceShareArns: []string{aws.ToString(arn)},
	})
	if err != nil {
		t.Fatalf("GetResourceShares: %v", err)
	}

	ramGolden(t).Assert(t.Name()+"_get_deleted", got)

	_, err = client.AssociateResourceShare(ctx, &ram.AssociateResourceShareInput{
		ResourceShareArn: arn,
		ResourceArns:     []string{ramSubnetARN},
	})

	var transition *types.InvalidStateTransitionException
	if !errors.As(err, &transition) {
		t.Errorf("associate with a deleted share: got %v", err)
	}
}

func TestRAM_Associations(t *testing.T) {
	client := newRAMClient(t)
	ctx := t.Context()

	arn := createRAMShare(t, client, &ram.CreateResourceShareInput{
		Name:         aws.String("test-ram-associations"),
		ResourceArns: []string{ramSubnetARN},
		Principals:   []string{ramExternalAccount},
	})

	associated, err := client.AssociateResourceShare(ctx, &ram.AssociateResourceShareInput{
		ResourceShareArn: aws.String(arn),
		ResourceArns:     []string{ramParameterARN},
		Principals:       []string{ramOUARN},
	})
	if err != nil {
		t.Fatalf("AssociateResourceShare: %v", err)
	}

	ramGolden(t).Assert(t.Name()+"_associate", associated)

	assertRAMShared(t, client, arn, t.Name()+"_shared")

	disassociated, err := client.DisassociateResourceShare(ctx, &ram.DisassociateResourceShareInput{
		ResourceShareArn: aws.String(arn),
		ResourceArns:     []string{ramSubnetARN},
		Principals:       []string{ramExternalAccount},
	})
	if err != nil {
		t.Fatalf("DisassociateResourceShare: %v", err)
	}

	ramGolden(t).Assert(t.Name()+"_disassociate", disassociated)

	assertRAMShared(t, client, arn, t.Name()+"_remaining")

	// Terraform looks a principal up this way to tell that it is gone.
	gone, err := client.GetResourceShareAssociations(ctx, &ram.GetResourceShareAssociationsInput{
		AssociationType:   types.ResourceShareAssociationTypePrincipal,
		Principal:         aws.String(ramExternalAccount),
		ResourceShareArns: []string{arn},
	})
	if err != nil {
		t.Fatalf("GetResourceShareAssociations: %v", err)
	}

	ramGolden(t).Assert(t.Name()+"_gone", gone)
}

// assertRAMShared records what the share shows as shared and with whom.
func assertRAMShared(t *testing.T, client *ram.Client, arn, name string) {
	t.Helper()

	resources, err := client.ListResources(t.Context(), &ram.ListResourcesInput{
		ResourceOwner:     types.ResourceOwnerSelf,
		ResourceShareArns: []string{arn},
	})
	if err != nil {
		t.Fatalf("ListResources: %v", err)
	}

	ramGolden(t).Assert(name+"_resources", resources)

	principals, err := client.ListPrincipals(t.Context(), &ram.ListPrincipalsInput{
		ResourceOwner:     types.ResourceOwnerSelf,
		ResourceShareArns: []string{arn},
	})
	if err != nil {
		t.Fatalf("ListPrincipals: %v", err)
	}

	ramGolden(t).Assert(name+"_principals", principals)
}

func TestRAM_Paging(t *testing.T) {
	client := newRAMClient(t)

	arn := createRAMShare(t, client, &ram.CreateResourceShareInput{
		Name:       aws.String("test-ram-paging"),
		Principals: []string{ramExternalAccount, ramOUARN},
	})

	paginator := ram.NewGetResourceShareAssociationsPaginator(client, &ram.GetResourceShareAssociationsInput{
		AssociationType:   types.ResourceShareAssociationTypePrincipal,
		ResourceShareArns: []string{arn},
		MaxResults:        aws.Int32(1),
	})

	var entities []string

	pages := 0

	for paginator.HasMorePages() {
		out, err := paginator.NextPage(t.Context())
		if err != nil {
			t.Fatalf("GetResourceShareAssociations: %v", err)
		}

		pages++

		for _, a := range out.ResourceShareAssociations {
			entities = append(entities, aws.ToString(a.AssociatedEntity))
		}
	}

	golden.New(t).Assert(t.Name(), struct {
		Pages    int
		Entities []string
	}{pages, entities})
}

func TestRAM_Tags(t *testing.T) {
	client := newRAMClient(t)
	ctx := t.Context()

	arn := createRAMShare(t, client, &ram.CreateResourceShareInput{
		Name: aws.String("test-ram-tags"),
		Tags: []types.Tag{{Key: aws.String("team"), Value: aws.String("a")}},
	})

	_, err := client.TagResource(ctx, &ram.TagResourceInput{
		ResourceShareArn: aws.String(arn),
		Tags: []types.Tag{
			{Key: aws.String("team"), Value: aws.String("b")},
			{Key: aws.String("stage"), Value: aws.String("dev")},
		},
	})
	if err != nil {
		t.Fatalf("TagResource: %v", err)
	}

	filtered := &ram.GetResourceSharesInput{
		ResourceOwner:     types.ResourceOwnerSelf,
		ResourceShareArns: []string{arn},
		TagFilters:        []types.TagFilter{{TagKey: aws.String("team"), TagValues: []string{"b"}}},
	}

	tagged, err := client.GetResourceShares(ctx, filtered)
	if err != nil {
		t.Fatalf("GetResourceShares: %v", err)
	}

	ramGolden(t).Assert(t.Name()+"_tagged", tagged)

	_, err = client.UntagResource(ctx, &ram.UntagResourceInput{
		ResourceShareArn: aws.String(arn),
		TagKeys:          []string{"team"},
	})
	if err != nil {
		t.Fatalf("UntagResource: %v", err)
	}

	untagged, err := client.GetResourceShares(ctx, filtered)
	if err != nil {
		t.Fatalf("GetResourceShares: %v", err)
	}

	ramGolden(t).Assert(t.Name()+"_untagged_filtered_out", untagged)

	filtered.TagFilters = nil

	remaining, err := client.GetResourceShares(ctx, filtered)
	if err != nil {
		t.Fatalf("GetResourceShares: %v", err)
	}

	ramGolden(t).Assert(t.Name()+"_remaining", remaining)
}

func TestRAM_Permissions(t *testing.T) {
	client := newRAMClient(t)
	ctx := t.Context()

	listed, err := client.ListPermissions(ctx, &ram.ListPermissionsInput{ResourceType: aws.String("SSM:parameter")})
	if err != nil {
		t.Fatalf("ListPermissions: %v", err)
	}

	ramGolden(t).Assert(t.Name()+"_list", listed)

	permission, err := client.GetPermission(ctx, &ram.GetPermissionInput{
		PermissionArn: aws.String(ramReadOnlyParameter),
	})
	if err != nil {
		t.Fatalf("GetPermission: %v", err)
	}

	ramGolden(t).Assert(t.Name()+"_get", permission)

	arn := createRAMShare(t, client, &ram.CreateResourceShareInput{
		Name:         aws.String("test-ram-permissions"),
		ResourceArns: []string{ramParameterARN},
	})

	assertRAMSharePermissions(t, client, arn, t.Name()+"_default")

	replace := &ram.AssociateResourceSharePermissionInput{
		ResourceShareArn: aws.String(arn),
		PermissionArn:    aws.String(ramParameterHistory),
	}

	_, err = client.AssociateResourceSharePermission(ctx, replace)
	if code := ramErrorCode(t, err); code != "InvalidParameterException" {
		t.Errorf("second permission without replace: code %s", code)
	}

	replace.Replace = aws.Bool(true)

	replaced, err := client.AssociateResourceSharePermission(ctx, replace)
	if err != nil {
		t.Fatalf("AssociateResourceSharePermission: %v", err)
	}

	ramGolden(t).Assert(t.Name()+"_replace", replaced)
	assertRAMSharePermissions(t, client, arn, t.Name()+"_replaced")

	remove := &ram.DisassociateResourceSharePermissionInput{
		ResourceShareArn: aws.String(arn),
		PermissionArn:    aws.String(ramParameterHistory),
	}

	_, err = client.DisassociateResourceSharePermission(ctx, remove)
	if code := ramErrorCode(t, err); code != "OperationNotPermittedException" {
		t.Errorf("removing a permission in use: code %s", code)
	}

	_, err = client.DisassociateResourceShare(ctx, &ram.DisassociateResourceShareInput{
		ResourceShareArn: aws.String(arn),
		ResourceArns:     []string{ramParameterARN},
	})
	if err != nil {
		t.Fatalf("DisassociateResourceShare: %v", err)
	}

	if _, err := client.DisassociateResourceSharePermission(ctx, remove); err != nil {
		t.Fatalf("DisassociateResourceSharePermission: %v", err)
	}

	assertRAMSharePermissions(t, client, arn, t.Name()+"_removed")
}

func assertRAMSharePermissions(t *testing.T, client *ram.Client, arn, name string) {
	t.Helper()

	out, err := client.ListResourceSharePermissions(t.Context(), &ram.ListResourceSharePermissionsInput{
		ResourceShareArn: aws.String(arn),
	})
	if err != nil {
		t.Fatalf("ListResourceSharePermissions: %v", err)
	}

	ramGolden(t).Assert(name, out)
}

func TestRAM_Errors(t *testing.T) {
	client := newRAMClient(t)
	ctx := t.Context()
	name := aws.String("test-ram-errors")

	closed := createRAMShare(t, client, &ram.CreateResourceShareInput{
		Name:                    name,
		AllowExternalPrincipals: aws.Bool(false),
	})
	missing := aws.String("arn:aws:ram:us-east-1:000000000000:resource-share/00000000-0000-0000-0000-000000000000")

	create := func(input *ram.CreateResourceShareInput) error {
		input.Name = name
		_, err := client.CreateResourceShare(ctx, input)

		return err
	}
	associate := func(principal string) error {
		_, err := client.AssociateResourceShare(ctx, &ram.AssociateResourceShareInput{
			ResourceShareArn: aws.String(closed),
			Principals:       []string{principal},
		})

		return err
	}

	_, getMissing := client.GetResourceShares(ctx, &ram.GetResourceSharesInput{
		ResourceOwner:     types.ResourceOwnerSelf,
		ResourceShareArns: []string{*missing},
	})
	_, deleteMalformed := client.DeleteResourceShare(ctx, &ram.DeleteResourceShareInput{
		ResourceShareArn: aws.String("not-an-arn"),
	})
	_, tagMissing := client.TagResource(ctx, &ram.TagResourceInput{
		ResourceShareArn: missing,
		Tags:             []types.Tag{{Key: aws.String("k"), Value: aws.String("v")}},
	})
	_, badToken := client.ListPermissions(ctx, &ram.ListPermissionsInput{NextToken: aws.String("bogus")})
	_, badMax := client.ListPermissions(ctx, &ram.ListPermissionsInput{MaxResults: aws.Int32(501)})
	_, badType := client.ListResources(ctx, &ram.ListResourcesInput{
		ResourceOwner: types.ResourceOwnerSelf,
		ResourceType:  aws.String("s3:Bucket"),
	})

	outcomes := map[string]string{}

	for scenario, err := range map[string]error{
		"external principal": associate(ramExternalAccount),
		"invalid principal":  associate("nobody"),
		"foreign resource": create(&ram.CreateResourceShareInput{
			ResourceArns: []string{"arn:aws:ec2:us-east-1:222222222222:subnet/subnet-1"},
		}),
		"unshareable resource": create(&ram.CreateResourceShareInput{ResourceArns: []string{"arn:aws:s3:::bucket"}}),
		"reserved tag": create(&ram.CreateResourceShareInput{
			Tags: []types.Tag{{Key: aws.String("aws:owner"), Value: aws.String("v")}},
		}),
		"missing share":     getMissing,
		"malformed ARN":     deleteMalformed,
		"tag missing share": tagMissing,
		"next token":        badToken,
		"max results":       badMax,
		"resource type":     badType,
	} {
		outcomes[scenario] = ramErrorCode(t, err)
	}

	golden.New(t).Assert(t.Name(), outcomes)
}
