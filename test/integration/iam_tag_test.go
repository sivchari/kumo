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

// TestIAM_ResourceTags tags a policy, an instance profile and an OIDC provider
// at creation and afterwards.
func TestIAM_ResourceTags(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	name := aws.String("iam-tagged")
	created := []types.Tag{{Key: aws.String("team"), Value: aws.String("a")}, {Key: aws.String("env"), Value: aws.String("dev")}}
	added := []types.Tag{{Key: aws.String("Env"), Value: aws.String("prod")}, {Key: aws.String("zone"), Value: aws.String("z")}}
	refused := iamRefusals{}

	policy := iamOK[*iam.CreatePolicyOutput](t)(client.CreatePolicy(ctx, &iam.CreatePolicyInput{
		PolicyName: name, PolicyDocument: aws.String(iamS3ReadPolicy), Tags: created,
	})).Policy.Arn
	profile := iamOK[*iam.CreateInstanceProfileOutput](t)(client.CreateInstanceProfile(ctx, &iam.CreateInstanceProfileInput{
		InstanceProfileName: name, Tags: created,
	}))
	provider := iamOK[*iam.CreateOpenIDConnectProviderOutput](t)(client.CreateOpenIDConnectProvider(ctx, &iam.CreateOpenIDConnectProviderInput{
		Url: aws.String("https://oidc.example.com/tagged"), Tags: created,
	}))
	arn := provider.OpenIDConnectProviderArn

	t.Cleanup(func() {
		bg := context.Background()
		_, _ = client.DeletePolicy(bg, &iam.DeletePolicyInput{PolicyArn: policy})
		_, _ = client.DeleteInstanceProfile(bg, &iam.DeleteInstanceProfileInput{InstanceProfileName: name})
		_, _ = client.DeleteOpenIDConnectProvider(bg, &iam.DeleteOpenIDConnectProviderInput{OpenIDConnectProviderArn: arn})
	})

	golden.New(t).Assert(t.Name()+"_created", [][]types.Tag{profile.InstanceProfile.Tags, provider.Tags})

	iamOK[*iam.TagPolicyOutput](t)(client.TagPolicy(ctx, &iam.TagPolicyInput{PolicyArn: policy, Tags: added}))
	iamOK[*iam.TagInstanceProfileOutput](t)(client.TagInstanceProfile(ctx, &iam.TagInstanceProfileInput{InstanceProfileName: name, Tags: added}))
	iamOK[*iam.TagOpenIDConnectProviderOutput](t)(client.TagOpenIDConnectProvider(ctx, &iam.TagOpenIDConnectProviderInput{
		OpenIDConnectProviderArn: arn, Tags: added,
	}))

	gotPolicy := iamOK[*iam.GetPolicyOutput](t)(client.GetPolicy(ctx, &iam.GetPolicyInput{PolicyArn: policy}))
	gotProfile := iamOK[*iam.GetInstanceProfileOutput](t)(client.GetInstanceProfile(ctx, &iam.GetInstanceProfileInput{InstanceProfileName: name}))
	gotProvider := iamOK[*iam.GetOpenIDConnectProviderOutput](t)(client.GetOpenIDConnectProvider(ctx, &iam.GetOpenIDConnectProviderInput{
		OpenIDConnectProviderArn: arn,
	}))
	golden.New(t).Assert(t.Name()+"_tagged", [][]types.Tag{gotPolicy.Policy.Tags, gotProfile.InstanceProfile.Tags, gotProvider.Tags})

	keys := []string{"TEAM", "absent"}
	iamOK[*iam.UntagPolicyOutput](t)(client.UntagPolicy(ctx, &iam.UntagPolicyInput{PolicyArn: policy, TagKeys: keys}))
	iamOK[*iam.UntagInstanceProfileOutput](t)(client.UntagInstanceProfile(ctx, &iam.UntagInstanceProfileInput{InstanceProfileName: name, TagKeys: keys}))
	iamOK[*iam.UntagOpenIDConnectProviderOutput](t)(client.UntagOpenIDConnectProvider(ctx, &iam.UntagOpenIDConnectProviderInput{
		OpenIDConnectProviderArn: arn, TagKeys: keys,
	}))

	// The first page of each listing, two tags long.
	page := aws.Int32(2)
	policyTags := iamOK[*iam.ListPolicyTagsOutput](t)(client.ListPolicyTags(ctx, &iam.ListPolicyTagsInput{PolicyArn: policy, MaxItems: page}))
	golden.New(t, iamIgnore).Assert(t.Name()+"_policy_tags", policyTags)
	profileTags := iamOK[*iam.ListInstanceProfileTagsOutput](t)(client.ListInstanceProfileTags(ctx, &iam.ListInstanceProfileTagsInput{
		InstanceProfileName: name,
	}))
	golden.New(t, iamIgnore).Assert(t.Name()+"_profile_tags", profileTags)
	providerTags := iamOK[*iam.ListOpenIDConnectProviderTagsOutput](t)(client.ListOpenIDConnectProviderTags(ctx,
		&iam.ListOpenIDConnectProviderTagsInput{OpenIDConnectProviderArn: arn}))
	golden.New(t, iamIgnore).Assert(t.Name()+"_provider_tags", providerTags)

	listed := iamOK[*iam.ListInstanceProfilesOutput](t)(client.ListInstanceProfiles(ctx, &iam.ListInstanceProfilesInput{}))
	for _, p := range listed.InstanceProfiles {
		if len(p.Tags) != 0 {
			t.Errorf("profile %s is listed with tags", aws.ToString(p.InstanceProfileName))
		}
	}

	_, err := client.TagPolicy(ctx, &iam.TagPolicyInput{PolicyArn: aws.String("arn:aws:iam::aws:policy/ReadOnlyAccess"), Tags: added})
	refused.add(t, "tag_aws_managed_policy", err)
	_, err = client.ListInstanceProfileTags(ctx, &iam.ListInstanceProfileTagsInput{InstanceProfileName: aws.String(iamMissing)})
	refused.add(t, "list_missing_profile", err)
	_, err = client.UntagOpenIDConnectProvider(ctx, &iam.UntagOpenIDConnectProviderInput{
		OpenIDConnectProviderArn: aws.String(*arn + "-missing"), TagKeys: keys,
	})
	refused.add(t, "untag_missing_provider", err)

	golden.New(t).Assert(t.Name()+"_refused", refused)
}
