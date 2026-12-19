//go:build integration

package integration

import (
	"context"
	"net/url"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	"github.com/sivchari/golden"
)

// iamPolicyVersionIgnore lists the dynamic fields of policy version responses.
var iamPolicyVersionIgnore = []string{"ResultMetadata", "CreateDate", "UpdateDate", "PolicyId", "Marker"}

// iamPolicyDocument returns a one-statement policy allowing action.
func iamPolicyDocument(action string) string {
	return `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Action":"` + action + `","Resource":"*"}]}`
}

// createIAMTestPolicy creates a managed policy and deletes it, together with
// its extra versions, when the test ends.
func createIAMTestPolicy(t *testing.T, client *iam.Client, name, document string) string {
	t.Helper()

	out, err := client.CreatePolicy(t.Context(), &iam.CreatePolicyInput{
		PolicyName:     aws.String(name),
		PolicyDocument: aws.String(document),
		Path:           aws.String("/iam-ver/"),
	})
	if err != nil {
		t.Fatalf("failed to create policy %s: %v", name, err)
	}

	arn := aws.ToString(out.Policy.Arn)

	t.Cleanup(func() {
		ctx := context.Background()

		if versions, err := client.ListPolicyVersions(ctx, &iam.ListPolicyVersionsInput{PolicyArn: aws.String(arn)}); err == nil {
			for _, v := range versions.Versions {
				if v.IsDefaultVersion {
					continue
				}

				_, _ = client.DeletePolicyVersion(ctx, &iam.DeletePolicyVersionInput{PolicyArn: aws.String(arn), VersionId: v.VersionId})
			}
		}

		_, _ = client.DeletePolicy(ctx, &iam.DeletePolicyInput{PolicyArn: aws.String(arn)})
	})

	return arn
}

func TestIAM_PolicyVersionLifecycle(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	ignore := golden.WithIgnoreFields(iamPolicyVersionIgnore...)

	arn := createIAMTestPolicy(t, client, "iam-ver-lifecycle", iamPolicyDocument("s3:GetObject"))

	// v2 is created without becoming the default, so reads still follow v1.
	v2, err := client.CreatePolicyVersion(ctx, &iam.CreatePolicyVersionInput{
		PolicyArn: aws.String(arn), PolicyDocument: aws.String(iamPolicyDocument("s3:PutObject")),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_create_v2", v2)

	policy, err := client.GetPolicy(ctx, &iam.GetPolicyInput{PolicyArn: aws.String(arn)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_policy_default_v1", policy)

	// v3 is created as the default.
	v3, err := client.CreatePolicyVersion(ctx, &iam.CreatePolicyVersionInput{
		PolicyArn: aws.String(arn), PolicyDocument: aws.String(iamPolicyDocument("s3:DeleteObject")), SetAsDefault: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_create_v3_default", v3)

	policy, err = client.GetPolicy(ctx, &iam.GetPolicyInput{PolicyArn: aws.String(arn)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_policy_default_v3", policy)

	listed, err := client.ListPolicyVersions(ctx, &iam.ListPolicyVersionsInput{PolicyArn: aws.String(arn)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_list", listed)

	got, err := client.GetPolicyVersion(ctx, &iam.GetPolicyVersionInput{PolicyArn: aws.String(arn), VersionId: aws.String("v2")})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_get_v2", got)

	// IAM URL-encodes the document; decoding it must give back what was created.
	decoded, err := url.QueryUnescape(aws.ToString(got.PolicyVersion.Document))
	if err != nil || decoded != iamPolicyDocument("s3:PutObject") {
		t.Errorf("decoded Document: got %q (err %v)", decoded, err)
	}

	if _, err := client.SetDefaultPolicyVersion(ctx, &iam.SetDefaultPolicyVersionInput{
		PolicyArn: aws.String(arn), VersionId: aws.String("v2"),
	}); err != nil {
		t.Fatal(err)
	}

	policy, err = client.GetPolicy(ctx, &iam.GetPolicyInput{PolicyArn: aws.String(arn)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_policy_default_v2", policy)

	v2Default, err := client.GetPolicyVersion(ctx, &iam.GetPolicyVersionInput{PolicyArn: aws.String(arn), VersionId: aws.String("v2")})
	if err != nil {
		t.Fatal(err)
	}

	if !v2Default.PolicyVersion.IsDefaultVersion {
		t.Error("v2 should report IsDefaultVersion after SetDefaultPolicyVersion")
	}

	if _, err := client.DeletePolicyVersion(ctx, &iam.DeletePolicyVersionInput{PolicyArn: aws.String(arn), VersionId: aws.String("v1")}); err != nil {
		t.Fatal(err)
	}

	afterDelete, err := client.ListPolicyVersions(ctx, &iam.ListPolicyVersionsInput{PolicyArn: aws.String(arn)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_list_after_delete_v1", afterDelete)

	// A version ID is never reused after its version is deleted.
	v4, err := client.CreatePolicyVersion(ctx, &iam.CreatePolicyVersionInput{
		PolicyArn: aws.String(arn), PolicyDocument: aws.String(iamPolicyDocument("s3:ListBucket")),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_create_v4", v4)
}

func TestIAM_PolicyVersionPaging(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	ignore := golden.WithIgnoreFields(iamPolicyVersionIgnore...)

	arn := createIAMTestPolicy(t, client, "iam-ver-paging", iamPolicyDocument("s3:GetObject"))

	for _, action := range []string{"s3:PutObject", "s3:ListBucket"} {
		if _, err := client.CreatePolicyVersion(ctx, &iam.CreatePolicyVersionInput{
			PolicyArn: aws.String(arn), PolicyDocument: aws.String(iamPolicyDocument(action)),
		}); err != nil {
			t.Fatal(err)
		}
	}

	first, err := client.ListPolicyVersions(ctx, &iam.ListPolicyVersionsInput{PolicyArn: aws.String(arn), MaxItems: aws.Int32(2)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_first", first)

	second, err := client.ListPolicyVersions(ctx, &iam.ListPolicyVersionsInput{PolicyArn: aws.String(arn), MaxItems: aws.Int32(2), Marker: first.Marker})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_second", second)
}

func TestIAM_PolicyVersionErrors(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()

	arn := createIAMTestPolicy(t, client, "iam-ver-errors", iamPolicyDocument("s3:GetObject"))
	missingArn := "arn:aws:iam::123456789012:policy/iam-ver/iam-ver-missing"

	errs := map[string]*iamError{}

	_, err := client.DeletePolicyVersion(ctx, &iam.DeletePolicyVersionInput{PolicyArn: aws.String(arn), VersionId: aws.String("v1")})
	errs["delete_default_version"] = iamErrorOf(t, err)

	_, err = client.GetPolicyVersion(ctx, &iam.GetPolicyVersionInput{PolicyArn: aws.String(arn), VersionId: aws.String("v9")})
	errs["get_missing_version"] = iamErrorOf(t, err)

	_, err = client.GetPolicyVersion(ctx, &iam.GetPolicyVersionInput{PolicyArn: aws.String(missingArn), VersionId: aws.String("v1")})
	errs["get_missing_policy"] = iamErrorOf(t, err)

	_, err = client.GetPolicyVersion(ctx, &iam.GetPolicyVersionInput{PolicyArn: aws.String(arn), VersionId: aws.String("one")})
	errs["get_invalid_version_id"] = iamErrorOf(t, err)

	_, err = client.DeletePolicyVersion(ctx, &iam.DeletePolicyVersionInput{PolicyArn: aws.String(arn), VersionId: aws.String("v9")})
	errs["delete_missing_version"] = iamErrorOf(t, err)

	_, err = client.DeletePolicyVersion(ctx, &iam.DeletePolicyVersionInput{PolicyArn: aws.String(missingArn), VersionId: aws.String("v1")})
	errs["delete_missing_policy"] = iamErrorOf(t, err)

	_, err = client.SetDefaultPolicyVersion(ctx, &iam.SetDefaultPolicyVersionInput{PolicyArn: aws.String(arn), VersionId: aws.String("v9")})
	errs["set_default_missing_version"] = iamErrorOf(t, err)

	_, err = client.SetDefaultPolicyVersion(ctx, &iam.SetDefaultPolicyVersionInput{PolicyArn: aws.String(missingArn), VersionId: aws.String("v1")})
	errs["set_default_missing_policy"] = iamErrorOf(t, err)

	_, err = client.CreatePolicyVersion(ctx, &iam.CreatePolicyVersionInput{PolicyArn: aws.String(missingArn), PolicyDocument: aws.String(iamPolicyDocument("s3:*"))})
	errs["create_missing_policy"] = iamErrorOf(t, err)

	_, err = client.CreatePolicyVersion(ctx, &iam.CreatePolicyVersionInput{PolicyArn: aws.String(arn), PolicyDocument: aws.String("{not json")})
	errs["create_malformed_document"] = iamErrorOf(t, err)

	_, err = client.ListPolicyVersions(ctx, &iam.ListPolicyVersionsInput{PolicyArn: aws.String(missingArn)})
	errs["list_missing_policy"] = iamErrorOf(t, err)

	_, err = client.ListPolicyVersions(ctx, &iam.ListPolicyVersionsInput{PolicyArn: aws.String(arn), Marker: aws.String("not-a-marker")})
	errs["list_invalid_marker"] = iamErrorOf(t, err)

	golden.New(t).Assert(t.Name(), errs)
}

func TestIAM_PolicyVersionLimit(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	ignore := golden.WithIgnoreFields(iamPolicyVersionIgnore...)

	arn := createIAMTestPolicy(t, client, "iam-ver-limit", iamPolicyDocument("s3:GetObject"))

	for range 4 { // v1 plus four more is the maximum of five
		if _, err := client.CreatePolicyVersion(ctx, &iam.CreatePolicyVersionInput{
			PolicyArn: aws.String(arn), PolicyDocument: aws.String(iamPolicyDocument("s3:PutObject")),
		}); err != nil {
			t.Fatal(err)
		}
	}

	_, err := client.CreatePolicyVersion(ctx, &iam.CreatePolicyVersionInput{
		PolicyArn: aws.String(arn), PolicyDocument: aws.String(iamPolicyDocument("s3:PutObject")),
	})
	if err == nil {
		t.Fatal("expected LimitExceeded for the sixth version")
	}

	golden.New(t).Assert(t.Name()+"_sixth", iamErrorOf(t, err))

	// A policy with extra versions cannot be deleted until they are removed.
	_, err = client.DeletePolicy(ctx, &iam.DeletePolicyInput{PolicyArn: aws.String(arn)})
	if err == nil {
		t.Fatal("expected DeleteConflict for a policy with several versions")
	}

	golden.New(t).Assert(t.Name()+"_delete_policy", iamErrorOf(t, err))

	// Deleting a version frees a slot, and the next ID continues after v5.
	if _, err := client.DeletePolicyVersion(ctx, &iam.DeletePolicyVersionInput{PolicyArn: aws.String(arn), VersionId: aws.String("v5")}); err != nil {
		t.Fatal(err)
	}

	next, err := client.CreatePolicyVersion(ctx, &iam.CreatePolicyVersionInput{
		PolicyArn: aws.String(arn), PolicyDocument: aws.String(iamPolicyDocument("s3:PutObject")),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_after_free", next)
}
