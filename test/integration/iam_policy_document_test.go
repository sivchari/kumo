//go:build integration

package integration

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	"github.com/aws/aws-sdk-go-v2/service/iam/types"
)

// requireEncodedTrustPolicy fails unless got is the URL-encoded form of want,
// which is how IAM reports a role's AssumeRolePolicyDocument.
func requireEncodedTrustPolicy(t *testing.T, got *string, want string) {
	t.Helper()

	if got == nil {
		t.Fatal("AssumeRolePolicyDocument is nil")
	}

	if strings.ContainsAny(*got, `{}" `) {
		t.Errorf("AssumeRolePolicyDocument is not URL-encoded: %q", *got)
	}

	decoded, err := url.QueryUnescape(*got)
	if err != nil {
		t.Fatalf("AssumeRolePolicyDocument does not decode: %v", err)
	}

	if decoded != want {
		t.Errorf("decoded AssumeRolePolicyDocument = %q, want %q", decoded, want)
	}
}

func TestIAM_TrustPolicyEncodedInListings(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	roleName := "test-encoded-trust-role"
	profileName := "test-encoded-trust-profile"
	trust := `{"Version": "2012-10-17", "Statement": [{"Effect": "Allow", "Principal": {"Service": "ec2.amazonaws.com"}, "Action": "sts:AssumeRole"}]}`

	if _, err := client.CreateRole(ctx, &iam.CreateRoleInput{
		RoleName:                 aws.String(roleName),
		AssumeRolePolicyDocument: aws.String(trust),
	}); err != nil {
		t.Fatalf("CreateRole: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteRole(context.Background(), &iam.DeleteRoleInput{RoleName: aws.String(roleName)})
	})

	if _, err := client.CreateInstanceProfile(ctx, &iam.CreateInstanceProfileInput{
		InstanceProfileName: aws.String(profileName),
	}); err != nil {
		t.Fatalf("CreateInstanceProfile: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteInstanceProfile(context.Background(), &iam.DeleteInstanceProfileInput{
			InstanceProfileName: aws.String(profileName),
		})
	})

	if _, err := client.AddRoleToInstanceProfile(ctx, &iam.AddRoleToInstanceProfileInput{
		InstanceProfileName: aws.String(profileName),
		RoleName:            aws.String(roleName),
	}); err != nil {
		t.Fatalf("AddRoleToInstanceProfile: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.RemoveRoleFromInstanceProfile(context.Background(), &iam.RemoveRoleFromInstanceProfileInput{
			InstanceProfileName: aws.String(profileName),
			RoleName:            aws.String(roleName),
		})
	})

	t.Run("ListRoles", func(t *testing.T) {
		out, err := client.ListRoles(ctx, &iam.ListRolesInput{})
		if err != nil {
			t.Fatal(err)
		}

		var found *types.Role

		for i := range out.Roles {
			if aws.ToString(out.Roles[i].RoleName) == roleName {
				found = &out.Roles[i]
			}
		}

		if found == nil {
			t.Fatalf("role %q not listed", roleName)
		}

		requireEncodedTrustPolicy(t, found.AssumeRolePolicyDocument, trust)
	})

	t.Run("GetInstanceProfile", func(t *testing.T) {
		out, err := client.GetInstanceProfile(ctx, &iam.GetInstanceProfileInput{InstanceProfileName: aws.String(profileName)})
		if err != nil {
			t.Fatal(err)
		}

		if len(out.InstanceProfile.Roles) != 1 {
			t.Fatalf("profile has %d roles, want 1", len(out.InstanceProfile.Roles))
		}

		requireEncodedTrustPolicy(t, out.InstanceProfile.Roles[0].AssumeRolePolicyDocument, trust)
	})

	t.Run("ListInstanceProfiles", func(t *testing.T) {
		out, err := client.ListInstanceProfiles(ctx, &iam.ListInstanceProfilesInput{})
		if err != nil {
			t.Fatal(err)
		}

		for _, p := range out.InstanceProfiles {
			if aws.ToString(p.InstanceProfileName) != profileName {
				continue
			}

			if len(p.Roles) != 1 {
				t.Fatalf("profile has %d roles, want 1", len(p.Roles))
			}

			requireEncodedTrustPolicy(t, p.Roles[0].AssumeRolePolicyDocument, trust)

			return
		}

		t.Fatalf("profile %q not listed", profileName)
	})

	t.Run("ListInstanceProfilesForRole", func(t *testing.T) {
		out, err := client.ListInstanceProfilesForRole(ctx, &iam.ListInstanceProfilesForRoleInput{RoleName: aws.String(roleName)})
		if err != nil {
			t.Fatal(err)
		}

		if len(out.InstanceProfiles) != 1 || len(out.InstanceProfiles[0].Roles) != 1 {
			t.Fatalf("unexpected profiles: %+v", out.InstanceProfiles)
		}

		requireEncodedTrustPolicy(t, out.InstanceProfiles[0].Roles[0].AssumeRolePolicyDocument, trust)
	})
}
