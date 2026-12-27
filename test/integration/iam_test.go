//go:build integration

package integration

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	"github.com/aws/aws-sdk-go-v2/service/iam/types"
	"github.com/aws/smithy-go"
	"github.com/sivchari/golden"
)

func newIAMClient(t *testing.T) *iam.Client {
	t.Helper()

	return iam.NewFromConfig(awsConfig(t), func(o *iam.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
	})
}

func TestIAM_CreateAndDeleteUser(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	userName := "test-user"

	// Create user
	createResult, err := client.CreateUser(ctx, &iam.CreateUserInput{
		UserName: aws.String(userName),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "UserId", "Arn", "CreateDate")).Assert(t.Name()+"_create", createResult)

	// Delete user
	_, err = client.DeleteUser(context.Background(), &iam.DeleteUserInput{
		UserName: aws.String(userName),
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestIAM_GetUser(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	userName := "test-get-user"

	// Create user
	_, err := client.CreateUser(ctx, &iam.CreateUserInput{
		UserName: aws.String(userName),
		Path:     aws.String("/developers/"),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteUser(context.Background(), &iam.DeleteUserInput{
			UserName: aws.String(userName),
		})
	})

	// Get user
	getResult, err := client.GetUser(ctx, &iam.GetUserInput{
		UserName: aws.String(userName),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "UserId", "Arn", "CreateDate")).Assert(t.Name()+"_get", getResult)
}

func TestIAM_ListUsers(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	userName := "test-list-user"

	// Create user
	_, err := client.CreateUser(ctx, &iam.CreateUserInput{
		UserName: aws.String(userName),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteUser(context.Background(), &iam.DeleteUserInput{
			UserName: aws.String(userName),
		})
	})

	// List users
	listResult, err := client.ListUsers(ctx, &iam.ListUsersInput{})
	if err != nil {
		t.Fatal(err)
	}

	found := false
	for _, user := range listResult.Users {
		if *user.UserName == userName {
			found = true
			break
		}
	}

	if !found {
		t.Errorf("expected to find user %s in list", userName)
	}
}

func TestIAM_CreateAndDeleteRole(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	roleName := "test-role"

	assumeRolePolicy := `{
		"Version": "2012-10-17",
		"Statement": [{
			"Effect": "Allow",
			"Principal": {"Service": "ec2.amazonaws.com"},
			"Action": "sts:AssumeRole"
		}]
	}`

	// Create role
	createResult, err := client.CreateRole(ctx, &iam.CreateRoleInput{
		RoleName:                 aws.String(roleName),
		AssumeRolePolicyDocument: aws.String(assumeRolePolicy),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "RoleId", "Arn", "CreateDate")).Assert(t.Name()+"_create", createResult)

	// Delete role
	_, err = client.DeleteRole(context.Background(), &iam.DeleteRoleInput{
		RoleName: aws.String(roleName),
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestIAM_GetRole(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	roleName := "test-get-role"

	assumeRolePolicy := `{
		"Version": "2012-10-17",
		"Statement": [{
			"Effect": "Allow",
			"Principal": {"Service": "lambda.amazonaws.com"},
			"Action": "sts:AssumeRole"
		}]
	}`

	// Create role
	_, err := client.CreateRole(ctx, &iam.CreateRoleInput{
		RoleName:                 aws.String(roleName),
		AssumeRolePolicyDocument: aws.String(assumeRolePolicy),
		Description:              aws.String("Test role"),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteRole(context.Background(), &iam.DeleteRoleInput{
			RoleName: aws.String(roleName),
		})
	})

	// Get role
	getResult, err := client.GetRole(ctx, &iam.GetRoleInput{
		RoleName: aws.String(roleName),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "RoleId", "Arn", "CreateDate")).Assert(t.Name()+"_get", getResult)
}

func TestIAM_ListRoles(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	roleName := "test-list-role"

	assumeRolePolicy := `{
		"Version": "2012-10-17",
		"Statement": [{
			"Effect": "Allow",
			"Principal": {"Service": "ec2.amazonaws.com"},
			"Action": "sts:AssumeRole"
		}]
	}`

	// Create role
	_, err := client.CreateRole(ctx, &iam.CreateRoleInput{
		RoleName:                 aws.String(roleName),
		AssumeRolePolicyDocument: aws.String(assumeRolePolicy),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteRole(context.Background(), &iam.DeleteRoleInput{
			RoleName: aws.String(roleName),
		})
	})

	// List roles
	listResult, err := client.ListRoles(ctx, &iam.ListRolesInput{})
	if err != nil {
		t.Fatal(err)
	}

	found := false
	for _, role := range listResult.Roles {
		if *role.RoleName == roleName {
			found = true
			break
		}
	}

	if !found {
		t.Errorf("expected to find role %s in list", roleName)
	}
}

func TestIAM_CreateAndDeletePolicy(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	policyName := "test-policy"

	policyDocument := `{
		"Version": "2012-10-17",
		"Statement": [{
			"Effect": "Allow",
			"Action": "s3:GetObject",
			"Resource": "*"
		}]
	}`

	// Create policy
	createResult, err := client.CreatePolicy(ctx, &iam.CreatePolicyInput{
		PolicyName:     aws.String(policyName),
		PolicyDocument: aws.String(policyDocument),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "PolicyId", "Arn", "CreateDate", "UpdateDate")).Assert(t.Name()+"_create", createResult)

	policyArn := createResult.Policy.Arn

	// Delete policy
	_, err = client.DeletePolicy(context.Background(), &iam.DeletePolicyInput{
		PolicyArn: policyArn,
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestIAM_GetPolicy(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	policyName := "test-get-policy"

	policyDocument := `{
		"Version": "2012-10-17",
		"Statement": [{
			"Effect": "Allow",
			"Action": "dynamodb:*",
			"Resource": "*"
		}]
	}`

	// Create policy
	createResult, err := client.CreatePolicy(ctx, &iam.CreatePolicyInput{
		PolicyName:     aws.String(policyName),
		PolicyDocument: aws.String(policyDocument),
		Description:    aws.String("Test policy"),
	})
	if err != nil {
		t.Fatal(err)
	}

	policyArn := createResult.Policy.Arn

	t.Cleanup(func() {
		_, _ = client.DeletePolicy(context.Background(), &iam.DeletePolicyInput{
			PolicyArn: policyArn,
		})
	})

	// Get policy
	getResult, err := client.GetPolicy(ctx, &iam.GetPolicyInput{
		PolicyArn: policyArn,
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "PolicyId", "Arn", "CreateDate", "UpdateDate")).Assert(t.Name()+"_get", getResult)
}

func TestIAM_AttachAndDetachUserPolicy(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	userName := "test-attach-user"
	policyName := "test-attach-policy"

	// Create user
	_, err := client.CreateUser(ctx, &iam.CreateUserInput{
		UserName: aws.String(userName),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Create policy
	policyDocument := `{"Version": "2012-10-17", "Statement": [{"Effect": "Allow", "Action": "*", "Resource": "*"}]}`
	createPolicyResult, err := client.CreatePolicy(ctx, &iam.CreatePolicyInput{
		PolicyName:     aws.String(policyName),
		PolicyDocument: aws.String(policyDocument),
	})
	if err != nil {
		t.Fatal(err)
	}

	policyArn := createPolicyResult.Policy.Arn

	t.Cleanup(func() {
		_, _ = client.DetachUserPolicy(context.Background(), &iam.DetachUserPolicyInput{
			UserName:  aws.String(userName),
			PolicyArn: policyArn,
		})
		_, _ = client.DeletePolicy(context.Background(), &iam.DeletePolicyInput{
			PolicyArn: policyArn,
		})
		_, _ = client.DeleteUser(context.Background(), &iam.DeleteUserInput{
			UserName: aws.String(userName),
		})
	})

	// Attach policy to user
	_, err = client.AttachUserPolicy(ctx, &iam.AttachUserPolicyInput{
		UserName:  aws.String(userName),
		PolicyArn: policyArn,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Detach policy from user
	_, err = client.DetachUserPolicy(context.Background(), &iam.DetachUserPolicyInput{
		UserName:  aws.String(userName),
		PolicyArn: policyArn,
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestIAM_AttachAndDetachRolePolicy(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	roleName := "test-attach-role"
	policyName := "test-attach-role-policy"

	assumeRolePolicy := `{"Version": "2012-10-17", "Statement": [{"Effect": "Allow", "Principal": {"Service": "ec2.amazonaws.com"}, "Action": "sts:AssumeRole"}]}`

	// Create role
	_, err := client.CreateRole(ctx, &iam.CreateRoleInput{
		RoleName:                 aws.String(roleName),
		AssumeRolePolicyDocument: aws.String(assumeRolePolicy),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Create policy
	policyDocument := `{"Version": "2012-10-17", "Statement": [{"Effect": "Allow", "Action": "*", "Resource": "*"}]}`
	createPolicyResult, err := client.CreatePolicy(ctx, &iam.CreatePolicyInput{
		PolicyName:     aws.String(policyName),
		PolicyDocument: aws.String(policyDocument),
	})
	if err != nil {
		t.Fatal(err)
	}

	policyArn := createPolicyResult.Policy.Arn

	t.Cleanup(func() {
		_, _ = client.DetachRolePolicy(context.Background(), &iam.DetachRolePolicyInput{
			RoleName:  aws.String(roleName),
			PolicyArn: policyArn,
		})
		_, _ = client.DeletePolicy(context.Background(), &iam.DeletePolicyInput{
			PolicyArn: policyArn,
		})
		_, _ = client.DeleteRole(context.Background(), &iam.DeleteRoleInput{
			RoleName: aws.String(roleName),
		})
	})

	// Attach policy to role
	_, err = client.AttachRolePolicy(ctx, &iam.AttachRolePolicyInput{
		RoleName:  aws.String(roleName),
		PolicyArn: policyArn,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Detach policy from role
	_, err = client.DetachRolePolicy(context.Background(), &iam.DetachRolePolicyInput{
		RoleName:  aws.String(roleName),
		PolicyArn: policyArn,
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestIAM_CreateAndDeleteAccessKey(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	userName := "test-access-key-user"

	// Create user
	_, err := client.CreateUser(ctx, &iam.CreateUserInput{
		UserName: aws.String(userName),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		// List and delete all access keys first
		listResult, err := client.ListAccessKeys(context.Background(), &iam.ListAccessKeysInput{
			UserName: aws.String(userName),
		})
		if err == nil && listResult != nil {
			for _, key := range listResult.AccessKeyMetadata {
				_, _ = client.DeleteAccessKey(context.Background(), &iam.DeleteAccessKeyInput{
					UserName:    aws.String(userName),
					AccessKeyId: key.AccessKeyId,
				})
			}
		}
		_, _ = client.DeleteUser(context.Background(), &iam.DeleteUserInput{
			UserName: aws.String(userName),
		})
	})

	// Create access key
	createResult, err := client.CreateAccessKey(ctx, &iam.CreateAccessKeyInput{
		UserName: aws.String(userName),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "AccessKeyId", "SecretAccessKey", "CreateDate")).Assert(t.Name()+"_create", createResult)

	// Delete access key
	_, err = client.DeleteAccessKey(context.Background(), &iam.DeleteAccessKeyInput{
		UserName:    aws.String(userName),
		AccessKeyId: createResult.AccessKey.AccessKeyId,
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestIAM_ListAccessKeys(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	userName := "test-list-access-keys-user"

	// Create user
	_, err := client.CreateUser(ctx, &iam.CreateUserInput{
		UserName: aws.String(userName),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Create access key
	createResult, err := client.CreateAccessKey(ctx, &iam.CreateAccessKeyInput{
		UserName: aws.String(userName),
	})
	if err != nil {
		t.Fatal(err)
	}

	accessKeyID := createResult.AccessKey.AccessKeyId

	t.Cleanup(func() {
		_, _ = client.DeleteAccessKey(context.Background(), &iam.DeleteAccessKeyInput{
			UserName:    aws.String(userName),
			AccessKeyId: accessKeyID,
		})
		_, _ = client.DeleteUser(context.Background(), &iam.DeleteUserInput{
			UserName: aws.String(userName),
		})
	})

	// List access keys
	listResult, err := client.ListAccessKeys(ctx, &iam.ListAccessKeysInput{
		UserName: aws.String(userName),
	})
	if err != nil {
		t.Fatal(err)
	}

	found := false
	for _, key := range listResult.AccessKeyMetadata {
		if *key.AccessKeyId == *accessKeyID {
			found = true
			break
		}
	}

	if !found {
		t.Errorf("expected to find access key %s in list", *accessKeyID)
	}
}

func TestIAM_UserNotFound(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()

	// Try to get non-existent user
	_, err := client.GetUser(ctx, &iam.GetUserInput{
		UserName: aws.String("non-existent-user"),
	})
	if err == nil {
		t.Fatal("expected error for non-existent user")
	}
}

func TestIAM_RoleNotFound(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()

	// Try to get non-existent role
	_, err := client.GetRole(ctx, &iam.GetRoleInput{
		RoleName: aws.String("non-existent-role"),
	})
	if err == nil {
		t.Fatal("expected error for non-existent role")
	}
}

func TestIAM_CreateUserWithTags(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	userName := "test-user-with-tags"

	// Create user with tags
	_, err := client.CreateUser(ctx, &iam.CreateUserInput{
		UserName: aws.String(userName),
		Tags: []types.Tag{
			{Key: aws.String("Environment"), Value: aws.String("test")},
			{Key: aws.String("Project"), Value: aws.String("awsim")},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteUser(context.Background(), &iam.DeleteUserInput{
			UserName: aws.String(userName),
		})
	})

	// Get user and verify
	getResult, err := client.GetUser(ctx, &iam.GetUserInput{
		UserName: aws.String(userName),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "UserId", "Arn", "CreateDate")).Assert(t.Name()+"_get", getResult)
}

func TestIAM_PutGetListDeleteRolePolicy(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	roleName := "test-inline-policy-role"
	policyName := "test-inline-policy"
	policyDoc := `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Action":"s3:GetObject","Resource":"*"}]}`

	if _, err := client.CreateRole(ctx, &iam.CreateRoleInput{
		RoleName:                 aws.String(roleName),
		AssumeRolePolicyDocument: aws.String(`{"Version":"2012-10-17","Statement":[]}`),
	}); err != nil {
		t.Fatalf("failed to create role: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteRole(context.Background(), &iam.DeleteRoleInput{
			RoleName: aws.String(roleName),
		})
	})

	if _, err := client.PutRolePolicy(ctx, &iam.PutRolePolicyInput{
		RoleName:       aws.String(roleName),
		PolicyName:     aws.String(policyName),
		PolicyDocument: aws.String(policyDoc),
	}); err != nil {
		t.Fatalf("failed to put role policy: %v", err)
	}

	listResult, err := client.ListRolePolicies(ctx, &iam.ListRolePoliciesInput{
		RoleName: aws.String(roleName),
	})
	if err != nil {
		t.Fatalf("failed to list role policies: %v", err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_list", listResult)

	getResult, err := client.GetRolePolicy(ctx, &iam.GetRolePolicyInput{
		RoleName:   aws.String(roleName),
		PolicyName: aws.String(policyName),
	})
	if err != nil {
		t.Fatalf("failed to get role policy: %v", err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_get", getResult)

	if _, err := client.DeleteRolePolicy(ctx, &iam.DeleteRolePolicyInput{
		RoleName:   aws.String(roleName),
		PolicyName: aws.String(policyName),
	}); err != nil {
		t.Fatalf("failed to delete role policy: %v", err)
	}

	listAfter, err := client.ListRolePolicies(ctx, &iam.ListRolePoliciesInput{
		RoleName: aws.String(roleName),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_list_after_delete", listAfter)
}

func TestIAM_ListAttachedRolePolicies(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	roleName := "test-attached-list-role"
	policyName := "test-list-managed-policy"

	policyResult, err := client.CreatePolicy(ctx, &iam.CreatePolicyInput{
		PolicyName:     aws.String(policyName),
		PolicyDocument: aws.String(`{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Action":"*","Resource":"*"}]}`),
	})
	if err != nil {
		t.Fatalf("failed to create policy: %v", err)
	}

	policyArn := *policyResult.Policy.Arn

	t.Cleanup(func() {
		_, _ = client.DeletePolicy(context.Background(), &iam.DeletePolicyInput{
			PolicyArn: aws.String(policyArn),
		})
	})

	if _, err := client.CreateRole(ctx, &iam.CreateRoleInput{
		RoleName:                 aws.String(roleName),
		AssumeRolePolicyDocument: aws.String(`{"Version":"2012-10-17","Statement":[]}`),
	}); err != nil {
		t.Fatalf("failed to create role: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DetachRolePolicy(context.Background(), &iam.DetachRolePolicyInput{
			RoleName:  aws.String(roleName),
			PolicyArn: aws.String(policyArn),
		})
		_, _ = client.DeleteRole(context.Background(), &iam.DeleteRoleInput{
			RoleName: aws.String(roleName),
		})
	})

	if _, err := client.AttachRolePolicy(ctx, &iam.AttachRolePolicyInput{
		RoleName:  aws.String(roleName),
		PolicyArn: aws.String(policyArn),
	}); err != nil {
		t.Fatalf("failed to attach role policy: %v", err)
	}

	listResult, err := client.ListAttachedRolePolicies(ctx, &iam.ListAttachedRolePoliciesInput{
		RoleName: aws.String(roleName),
	})
	if err != nil {
		t.Fatalf("failed to list attached role policies: %v", err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "PolicyArn")).Assert(t.Name(), listResult)
}

func TestIAM_OpenIDConnectProvider(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()

	createResult, err := client.CreateOpenIDConnectProvider(ctx, &iam.CreateOpenIDConnectProviderInput{
		Url:            aws.String("https://token.actions.githubusercontent.com"),
		ClientIDList:   []string{"sts.amazonaws.com"},
		ThumbprintList: []string{"6938fd4d98bab03faadb97b34396831e3780aea1"},
	})
	if err != nil {
		t.Fatalf("failed to create OIDC provider: %v", err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "OpenIDConnectProviderArn")).Assert(t.Name()+"_create", createResult)

	arn := *createResult.OpenIDConnectProviderArn

	t.Cleanup(func() {
		_, _ = client.DeleteOpenIDConnectProvider(context.Background(), &iam.DeleteOpenIDConnectProviderInput{
			OpenIDConnectProviderArn: aws.String(arn),
		})
	})

	getResult, err := client.GetOpenIDConnectProvider(ctx, &iam.GetOpenIDConnectProviderInput{
		OpenIDConnectProviderArn: aws.String(arn),
	})
	if err != nil {
		t.Fatalf("failed to get OIDC provider: %v", err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "CreateDate")).Assert(t.Name()+"_get", getResult)

	listResult, err := client.ListOpenIDConnectProviders(ctx, &iam.ListOpenIDConnectProvidersInput{})
	if err != nil {
		t.Fatalf("failed to list OIDC providers: %v", err)
	}

	found := false
	for _, p := range listResult.OpenIDConnectProviderList {
		if p.Arn != nil && *p.Arn == arn {
			found = true

			break
		}
	}
	if !found {
		t.Fatalf("created OIDC provider %s not present in list", arn)
	}

	if _, err := client.UpdateOpenIDConnectProviderThumbprint(ctx, &iam.UpdateOpenIDConnectProviderThumbprintInput{
		OpenIDConnectProviderArn: aws.String(arn),
		ThumbprintList:           []string{"a031c46782e6e6c662c2c87c76da9aa62ccabd8e"},
	}); err != nil {
		t.Fatalf("failed to update thumbprint: %v", err)
	}

	getAfter, err := client.GetOpenIDConnectProvider(ctx, &iam.GetOpenIDConnectProviderInput{
		OpenIDConnectProviderArn: aws.String(arn),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "CreateDate")).Assert(t.Name()+"_get_after_update", getAfter)
}

func TestIAM_InstanceProfileLifecycle(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	roleName := "test-ip-role"
	profileName := "test-ip-profile"

	if _, err := client.CreateRole(ctx, &iam.CreateRoleInput{
		RoleName:                 aws.String(roleName),
		AssumeRolePolicyDocument: aws.String(`{"Version":"2012-10-17","Statement":[]}`),
	}); err != nil {
		t.Fatalf("CreateRole: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteRole(context.Background(), &iam.DeleteRoleInput{
			RoleName: aws.String(roleName),
		})
	})

	createRes, err := client.CreateInstanceProfile(ctx, &iam.CreateInstanceProfileInput{
		InstanceProfileName: aws.String(profileName),
	})
	if err != nil {
		t.Fatalf("CreateInstanceProfile: %v", err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "InstanceProfileId", "Arn", "CreateDate")).Assert(t.Name()+"_create", createRes)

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

	getRes, err := client.GetInstanceProfile(ctx, &iam.GetInstanceProfileInput{
		InstanceProfileName: aws.String(profileName),
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := len(getRes.InstanceProfile.Roles); got != 1 || *getRes.InstanceProfile.Roles[0].RoleName != roleName {
		t.Errorf("after AddRole, profile.Roles = %d entries, want 1 with name %q", got, roleName)
	}

	listRes, err := client.ListInstanceProfilesForRole(ctx, &iam.ListInstanceProfilesForRoleInput{
		RoleName: aws.String(roleName),
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := len(listRes.InstanceProfiles); got != 1 || *listRes.InstanceProfiles[0].InstanceProfileName != profileName {
		t.Errorf("ListInstanceProfilesForRole returned %d entries, want 1 with profile %q", got, profileName)
	}

	if _, err := client.RemoveRoleFromInstanceProfile(ctx, &iam.RemoveRoleFromInstanceProfileInput{
		InstanceProfileName: aws.String(profileName),
		RoleName:            aws.String(roleName),
	}); err != nil {
		t.Fatalf("RemoveRoleFromInstanceProfile: %v", err)
	}

	getAfter, err := client.GetInstanceProfile(ctx, &iam.GetInstanceProfileInput{
		InstanceProfileName: aws.String(profileName),
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := len(getAfter.InstanceProfile.Roles); got != 0 {
		t.Errorf("after RemoveRole, profile.Roles = %d entries, want 0", got)
	}
}

func TestIAM_UpdateRole(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	roleName := "test-update-role"

	if _, err := client.CreateRole(ctx, &iam.CreateRoleInput{
		RoleName:                 aws.String(roleName),
		AssumeRolePolicyDocument: aws.String(`{"Version":"2012-10-17","Statement":[]}`),
		Description:              aws.String("before"),
		MaxSessionDuration:       aws.Int32(3600),
	}); err != nil {
		t.Fatalf("CreateRole: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteRole(context.Background(), &iam.DeleteRoleInput{
			RoleName: aws.String(roleName),
		})
	})

	if _, err := client.UpdateRole(ctx, &iam.UpdateRoleInput{
		RoleName:           aws.String(roleName),
		Description:        aws.String("after"),
		MaxSessionDuration: aws.Int32(7200),
	}); err != nil {
		t.Fatalf("UpdateRole: %v", err)
	}

	getResult, err := client.GetRole(ctx, &iam.GetRoleInput{
		RoleName: aws.String(roleName),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "RoleId", "Arn", "CreateDate")).Assert(t.Name()+"_get_after_update", getResult)

	// MaxSessionDuration-only update must leave Description untouched.
	if _, err := client.UpdateRole(ctx, &iam.UpdateRoleInput{
		RoleName:           aws.String(roleName),
		MaxSessionDuration: aws.Int32(10800),
	}); err != nil {
		t.Fatalf("UpdateRole (partial): %v", err)
	}

	getPartial, err := client.GetRole(ctx, &iam.GetRoleInput{
		RoleName: aws.String(roleName),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "RoleId", "Arn", "CreateDate")).Assert(t.Name()+"_get_after_partial_update", getPartial)
}

func TestIAM_UpdateAssumeRolePolicy(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	roleName := "test-update-trust-policy-role"

	if _, err := client.CreateRole(ctx, &iam.CreateRoleInput{
		RoleName: aws.String(roleName),
		AssumeRolePolicyDocument: aws.String(
			`{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":{"Service":"ec2.amazonaws.com"},"Action":"sts:AssumeRole"}]}`),
	}); err != nil {
		t.Fatalf("CreateRole: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteRole(context.Background(), &iam.DeleteRoleInput{
			RoleName: aws.String(roleName),
		})
	})

	if _, err := client.UpdateAssumeRolePolicy(ctx, &iam.UpdateAssumeRolePolicyInput{
		RoleName: aws.String(roleName),
		PolicyDocument: aws.String(
			`{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":{"Service":"lambda.amazonaws.com"},"Action":"sts:AssumeRole"}]}`),
	}); err != nil {
		t.Fatalf("UpdateAssumeRolePolicy: %v", err)
	}

	getResult, err := client.GetRole(ctx, &iam.GetRoleInput{
		RoleName: aws.String(roleName),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "RoleId", "Arn", "CreateDate")).Assert(t.Name()+"_get", getResult)
}

func TestIAM_TagRoleUpsert(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	roleName := "test-tag-role-upsert"

	if _, err := client.CreateRole(ctx, &iam.CreateRoleInput{
		RoleName:                 aws.String(roleName),
		AssumeRolePolicyDocument: aws.String(`{"Version":"2012-10-17","Statement":[]}`),
		Tags: []types.Tag{
			{Key: aws.String("Name"), Value: aws.String("first")},
			{Key: aws.String("Owner"), Value: aws.String("team-a")},
		},
	}); err != nil {
		t.Fatalf("CreateRole: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteRole(context.Background(), &iam.DeleteRoleInput{
			RoleName: aws.String(roleName),
		})
	})

	// TagRole must upsert by key: "Name" is overwritten, "Owner" is
	// preserved, "alchemy_stage" is appended.
	if _, err := client.TagRole(ctx, &iam.TagRoleInput{
		RoleName: aws.String(roleName),
		Tags: []types.Tag{
			{Key: aws.String("Name"), Value: aws.String("second")},
			{Key: aws.String("alchemy_stage"), Value: aws.String("dev")},
		},
	}); err != nil {
		t.Fatalf("TagRole: %v", err)
	}

	getResult, err := client.GetRole(ctx, &iam.GetRoleInput{
		RoleName: aws.String(roleName),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "RoleId", "Arn", "CreateDate")).Assert(t.Name()+"_get", getResult)
}

func TestIAM_UpdateRoleNotFound(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()

	_, err := client.UpdateRole(ctx, &iam.UpdateRoleInput{
		RoleName:    aws.String("no-such-role"),
		Description: aws.String("x"),
	})
	if err == nil {
		t.Fatal("expected error from UpdateRole on missing role")
	}

	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) || apiErr.ErrorCode() != "NoSuchEntity" {
		t.Fatalf("expected NoSuchEntity, got: %T: %v", err, err)
	}

	_, err = client.UpdateAssumeRolePolicy(ctx, &iam.UpdateAssumeRolePolicyInput{
		RoleName:       aws.String("no-such-role"),
		PolicyDocument: aws.String(`{"Version":"2012-10-17","Statement":[]}`),
	})
	if err == nil {
		t.Fatal("expected error from UpdateAssumeRolePolicy on missing role")
	}

	if !errors.As(err, &apiErr) || apiErr.ErrorCode() != "NoSuchEntity" {
		t.Fatalf("expected NoSuchEntity, got: %T: %v", err, err)
	}
}

const (
	iamPagingPath   = "/paging/"
	iamPagingRole   = "paging-role-a"
	iamPagingUser   = "paging-user-a"
	iamPagingPolicy = `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Action":"s3:GetObject","Resource":"*"}]}`
)

// createIAMPagingResources creates three of everything the lists of
// TestIAM_ListPagingBoundaries return, and two access keys, and deletes them
// when the test ends.
func createIAMPagingResources(t *testing.T, client *iam.Client) {
	t.Helper()

	ctx := t.Context()
	check := func(err error) {
		t.Helper()

		if err != nil {
			t.Fatal(err)
		}
	}

	for _, suffix := range []string{"c", "a", "b"} {
		createIAMPagingPrincipals(t, client, suffix)
	}

	for _, suffix := range []string{"c", "a", "b"} {
		name := "paging-profile-" + suffix

		_, err := client.PutRolePolicy(ctx, &iam.PutRolePolicyInput{
			RoleName: aws.String(iamPagingRole), PolicyName: aws.String("inline-" + suffix),
			PolicyDocument: aws.String(iamPagingPolicy),
		})
		check(err)

		_, err = client.CreateInstanceProfile(ctx, &iam.CreateInstanceProfileInput{
			InstanceProfileName: aws.String(name), Path: aws.String(iamPagingPath),
		})
		check(err)

		_, err = client.AddRoleToInstanceProfile(ctx, &iam.AddRoleToInstanceProfileInput{
			InstanceProfileName: aws.String(name), RoleName: aws.String(iamPagingRole),
		})
		check(err)

		t.Cleanup(func() {
			cleanup := context.Background()
			_, _ = client.RemoveRoleFromInstanceProfile(cleanup, &iam.RemoveRoleFromInstanceProfileInput{
				InstanceProfileName: aws.String(name), RoleName: aws.String(iamPagingRole),
			})
			_, _ = client.DeleteInstanceProfile(cleanup, &iam.DeleteInstanceProfileInput{InstanceProfileName: aws.String(name)})
			_, _ = client.DeleteRolePolicy(cleanup, &iam.DeleteRolePolicyInput{
				RoleName: aws.String(iamPagingRole), PolicyName: aws.String("inline-" + suffix),
			})
		})
	}

	for range 2 {
		out, err := client.CreateAccessKey(ctx, &iam.CreateAccessKeyInput{UserName: aws.String(iamPagingUser)})
		check(err)
		t.Cleanup(func() {
			_, _ = client.DeleteAccessKey(context.Background(), &iam.DeleteAccessKeyInput{
				UserName: aws.String(iamPagingUser), AccessKeyId: out.AccessKey.AccessKeyId,
			})
		})
	}
}

// createIAMPagingPrincipals creates a user, a role and a policy, and deletes
// all of them when the test ends.
func createIAMPagingPrincipals(t *testing.T, client *iam.Client, suffix string) {
	t.Helper()

	ctx := t.Context()
	user, role := "paging-user-"+suffix, "paging-role-"+suffix

	if _, err := client.CreateUser(ctx, &iam.CreateUserInput{
		UserName: aws.String(user), Path: aws.String(iamPagingPath),
	}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteUser(context.Background(), &iam.DeleteUserInput{UserName: aws.String(user)})
	})

	if _, err := client.CreateRole(ctx, &iam.CreateRoleInput{
		RoleName: aws.String(role), Path: aws.String(iamPagingPath),
		AssumeRolePolicyDocument: aws.String(`{"Version":"2012-10-17","Statement":[]}`),
	}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteRole(context.Background(), &iam.DeleteRoleInput{RoleName: aws.String(role)})
	})

	policy, err := client.CreatePolicy(ctx, &iam.CreatePolicyInput{
		PolicyName: aws.String("paging-policy-" + suffix), Path: aws.String(iamPagingPath),
		PolicyDocument: aws.String(iamPagingPolicy),
	})
	if err != nil {
		t.Fatal(err)
	}

	arn := policy.Policy.Arn

	t.Cleanup(func() {
		_, _ = client.DeletePolicy(context.Background(), &iam.DeletePolicyInput{PolicyArn: arn})
	})
}

// attachIAMPagingPolicies attaches the policies to the role the lists are read
// from, which has to exist first. Call it after the resources are created, so
// that it detaches them before the role and the policies are deleted.
func attachIAMPagingPolicies(t *testing.T, client *iam.Client) {
	t.Helper()

	out, err := client.ListPolicies(t.Context(), &iam.ListPoliciesInput{PathPrefix: aws.String(iamPagingPath)})
	if err != nil {
		t.Fatal(err)
	}

	for _, policy := range out.Policies {
		if _, err := client.AttachRolePolicy(t.Context(), &iam.AttachRolePolicyInput{
			RoleName: aws.String(iamPagingRole), PolicyArn: policy.Arn,
		}); err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			_, _ = client.DetachRolePolicy(context.Background(), &iam.DetachRolePolicyInput{
				RoleName: aws.String(iamPagingRole), PolicyArn: policy.Arn,
			})
		})
	}
}

// iamNames returns the name of each item.
func iamNames[T any](items []T, name func(T) *string) []string {
	names := make([]string, 0, len(items))
	for _, item := range items {
		names = append(names, aws.ToString(name(item)))
	}

	return names
}

// iamPagingLists reads one page of each list of the paging resources.
func iamPagingLists(client *iam.Client) map[string]sizedListFunc {
	path, role, user := aws.String(iamPagingPath), aws.String(iamPagingRole), aws.String(iamPagingUser)
	check := func(t *testing.T, err error) {
		t.Helper()

		if err != nil {
			t.Fatal(err)
		}
	}

	return map[string]sizedListFunc{
		"ListUsers": func(t *testing.T, limit int32, marker *string) ([]string, *string, bool) {
			t.Helper()

			out, err := client.ListUsers(t.Context(), &iam.ListUsersInput{PathPrefix: path, MaxItems: aws.Int32(limit), Marker: marker})
			check(t, err)

			return iamNames(out.Users, func(u types.User) *string { return u.UserName }), out.Marker, out.IsTruncated
		},
		"ListRoles": func(t *testing.T, limit int32, marker *string) ([]string, *string, bool) {
			t.Helper()

			out, err := client.ListRoles(t.Context(), &iam.ListRolesInput{PathPrefix: path, MaxItems: aws.Int32(limit), Marker: marker})
			check(t, err)

			return iamNames(out.Roles, func(r types.Role) *string { return r.RoleName }), out.Marker, out.IsTruncated
		},
		"ListPolicies": func(t *testing.T, limit int32, marker *string) ([]string, *string, bool) {
			t.Helper()

			out, err := client.ListPolicies(t.Context(), &iam.ListPoliciesInput{PathPrefix: path, MaxItems: aws.Int32(limit), Marker: marker})
			check(t, err)

			return iamNames(out.Policies, func(p types.Policy) *string { return p.PolicyName }), out.Marker, out.IsTruncated
		},
		"ListInstanceProfiles": func(t *testing.T, limit int32, marker *string) ([]string, *string, bool) {
			t.Helper()

			out, err := client.ListInstanceProfiles(t.Context(), &iam.ListInstanceProfilesInput{PathPrefix: path, MaxItems: aws.Int32(limit), Marker: marker})
			check(t, err)

			return iamNames(out.InstanceProfiles, func(p types.InstanceProfile) *string { return p.InstanceProfileName }), out.Marker, out.IsTruncated
		},
		"ListInstanceProfilesForRole": func(t *testing.T, limit int32, marker *string) ([]string, *string, bool) {
			t.Helper()

			out, err := client.ListInstanceProfilesForRole(t.Context(), &iam.ListInstanceProfilesForRoleInput{RoleName: role, MaxItems: aws.Int32(limit), Marker: marker})
			check(t, err)

			return iamNames(out.InstanceProfiles, func(p types.InstanceProfile) *string { return p.InstanceProfileName }), out.Marker, out.IsTruncated
		},
		"ListRolePolicies": func(t *testing.T, limit int32, marker *string) ([]string, *string, bool) {
			t.Helper()

			out, err := client.ListRolePolicies(t.Context(), &iam.ListRolePoliciesInput{RoleName: role, MaxItems: aws.Int32(limit), Marker: marker})
			check(t, err)

			return out.PolicyNames, out.Marker, out.IsTruncated
		},
		"ListAttachedRolePolicies": func(t *testing.T, limit int32, marker *string) ([]string, *string, bool) {
			t.Helper()

			out, err := client.ListAttachedRolePolicies(t.Context(), &iam.ListAttachedRolePoliciesInput{RoleName: role, MaxItems: aws.Int32(limit), Marker: marker})
			check(t, err)

			return iamNames(out.AttachedPolicies, func(p types.AttachedPolicy) *string { return p.PolicyName }), out.Marker, out.IsTruncated
		},
		"ListAccessKeys": func(t *testing.T, limit int32, marker *string) ([]string, *string, bool) {
			t.Helper()

			out, err := client.ListAccessKeys(t.Context(), &iam.ListAccessKeysInput{UserName: user, MaxItems: aws.Int32(limit), Marker: marker})
			check(t, err)

			return iamNames(out.AccessKeyMetadata, func(k types.AccessKeyMetadata) *string { return k.AccessKeyId }), out.Marker, out.IsTruncated
		},
	}
}

func TestIAM_ListPagingBoundaries(t *testing.T) {
	client := newIAMClient(t)
	createIAMPagingResources(t, client)
	attachIAMPagingPolicies(t, client)

	outcomes := map[string]map[string]pageOutcome{}

	for operation, list := range iamPagingLists(client) {
		total := int32(3)
		if operation == "ListAccessKeys" {
			total = 2
		}

		outcomes[operation] = pageAroundEnd(t, list, total)

		_, _, more := list(t, total+1, nil)
		if more {
			t.Errorf("%s: a page larger than the list reports more items", operation)
		}
	}

	// Access key IDs differ on every run.
	for name, page := range outcomes["ListAccessKeys"] {
		page.Items = strconv.Itoa(len(strings.Split(page.Items, ",")))
		outcomes["ListAccessKeys"][name] = page
	}

	golden.New(t).Assert(t.Name(), outcomes)

	_, err := client.ListUsers(t.Context(), &iam.ListUsersInput{MaxItems: aws.Int32(1001)})
	assertAPIErrorCode(t, err, "ValidationError")

	_, err = client.ListRoles(t.Context(), &iam.ListRolesInput{Marker: aws.String("not-a-marker")})
	assertAPIErrorCode(t, err, "ValidationError")

	// A bad MaxItems is reported before the parent is looked up.
	missing, tooMany := aws.String("paging-missing"), aws.Int32(1001)

	_, err = client.ListRolePolicies(t.Context(), &iam.ListRolePoliciesInput{RoleName: missing, MaxItems: tooMany})
	assertAPIErrorCode(t, err, "ValidationError")

	_, err = client.ListAttachedRolePolicies(t.Context(), &iam.ListAttachedRolePoliciesInput{RoleName: missing, MaxItems: tooMany})
	assertAPIErrorCode(t, err, "ValidationError")

	_, err = client.ListInstanceProfilesForRole(t.Context(), &iam.ListInstanceProfilesForRoleInput{RoleName: missing, MaxItems: tooMany})
	assertAPIErrorCode(t, err, "ValidationError")

	_, err = client.ListAccessKeys(t.Context(), &iam.ListAccessKeysInput{UserName: missing, MaxItems: tooMany})
	assertAPIErrorCode(t, err, "ValidationError")
}
