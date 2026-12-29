//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	"github.com/aws/aws-sdk-go-v2/service/iam/types"
	"github.com/sivchari/golden"
)

// TestIAM_PermissionsBoundary sets, replaces and removes the boundary of a user
// and of a role.
func TestIAM_PermissionsBoundary(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	name := aws.String("iam-boundary-entity")
	managed := aws.String("arn:aws:iam::aws:policy/PowerUserAccess")
	missing := aws.String("arn:aws:iam::000000000000:policy/iam-boundary-missing")
	refused := iamRefusals{}

	customer := aws.String(createIAMTestPolicy(t, client, "iam-boundary-policy", "/"))

	createdUser := iamOK[*iam.CreateUserOutput](t)(client.CreateUser(ctx, &iam.CreateUserInput{UserName: name, PermissionsBoundary: customer}))
	createdRole := iamOK[*iam.CreateRoleOutput](t)(client.CreateRole(ctx, &iam.CreateRoleInput{
		RoleName: name, PermissionsBoundary: customer, AssumeRolePolicyDocument: aws.String(iamTrustPolicy),
	}))

	t.Cleanup(func() {
		bg := context.Background()
		_, _ = client.DeleteUser(bg, &iam.DeleteUserInput{UserName: name})
		_, _ = client.DeleteRole(bg, &iam.DeleteRoleInput{RoleName: name})
	})

	// boundaries reads those of the user and of the role.
	boundaries := func() []*types.AttachedPermissionsBoundary {
		t.Helper()

		user := iamOK[*iam.GetUserOutput](t)(client.GetUser(ctx, &iam.GetUserInput{UserName: name}))
		role := iamOK[*iam.GetRoleOutput](t)(client.GetRole(ctx, &iam.GetRoleInput{RoleName: name}))

		return []*types.AttachedPermissionsBoundary{user.User.PermissionsBoundary, role.Role.PermissionsBoundary}
	}

	golden.New(t).Assert(t.Name()+"_created", []*types.AttachedPermissionsBoundary{
		createdUser.User.PermissionsBoundary, createdRole.Role.PermissionsBoundary,
	})

	_, err := client.DeletePolicy(ctx, &iam.DeletePolicyInput{PolicyArn: customer})
	refused.add(t, "delete_policy_in_use", err)

	iamOK[*iam.PutUserPermissionsBoundaryOutput](t)(client.PutUserPermissionsBoundary(ctx, &iam.PutUserPermissionsBoundaryInput{
		UserName: name, PermissionsBoundary: managed,
	}))
	iamOK[*iam.PutRolePermissionsBoundaryOutput](t)(client.PutRolePermissionsBoundary(ctx, &iam.PutRolePermissionsBoundaryInput{
		RoleName: name, PermissionsBoundary: managed,
	}))
	golden.New(t).Assert(t.Name()+"_replaced", boundaries())

	iamOK[*iam.DeleteUserPermissionsBoundaryOutput](t)(client.DeleteUserPermissionsBoundary(ctx, &iam.DeleteUserPermissionsBoundaryInput{UserName: name}))
	iamOK[*iam.DeleteRolePermissionsBoundaryOutput](t)(client.DeleteRolePermissionsBoundary(ctx, &iam.DeleteRolePermissionsBoundaryInput{RoleName: name}))
	golden.New(t).Assert(t.Name()+"_removed", boundaries())

	_, err = client.PutUserPermissionsBoundary(ctx, &iam.PutUserPermissionsBoundaryInput{UserName: name, PermissionsBoundary: missing})
	refused.add(t, "user_missing_policy", err)
	_, err = client.PutRolePermissionsBoundary(ctx, &iam.PutRolePermissionsBoundaryInput{RoleName: name, PermissionsBoundary: missing})
	refused.add(t, "role_missing_policy", err)
	_, err = client.CreateUser(ctx, &iam.CreateUserInput{UserName: aws.String("iam-boundary-refused"), PermissionsBoundary: missing})
	refused.add(t, "create_user_missing_policy", err)
	_, err = client.PutRolePermissionsBoundary(ctx, &iam.PutRolePermissionsBoundaryInput{RoleName: aws.String(iamMissing), PermissionsBoundary: managed})
	refused.add(t, "missing_role", err)

	golden.New(t).Assert(t.Name()+"_refused", refused)
}
