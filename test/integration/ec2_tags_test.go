//go:build integration

package integration

import (
	"context"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

// tagsOf returns the tags of a resource as "key=value" in the order of
// DescribeTags.
func tagsOf(t *testing.T, client *ec2.Client, id string) string {
	t.Helper()

	out, err := client.DescribeTags(t.Context(), &ec2.DescribeTagsInput{
		Filters: []types.Filter{filter("resource-id", id)},
	})
	if err != nil {
		t.Fatal(err)
	}

	held := make([]string, 0, len(out.Tags))
	for _, tag := range out.Tags {
		held = append(held, aws.ToString(tag.Key)+"="+aws.ToString(tag.Value))
	}

	return strings.Join(held, " ")
}

// CreateSecurityGroup answers with the tags it was given.
func TestEC2_CreateSecurityGroup_TagSpecifications(t *testing.T) {
	client := newEC2Client(t)
	vpcID := newTestVpc(t, client, "10.72.0.0/16")

	out, err := client.CreateSecurityGroup(t.Context(), &ec2.CreateSecurityGroupInput{
		GroupName: aws.String("tagged-at-creation"), Description: aws.String("d"), VpcId: aws.String(vpcID),
		TagSpecifications: []types.TagSpecification{
			{ResourceType: types.ResourceTypeSecurityGroup, Tags: tags("Name", "web")},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteSecurityGroup(context.Background(), &ec2.DeleteSecurityGroupInput{GroupId: out.GroupId})
	})

	if len(out.Tags) != 1 || aws.ToString(out.Tags[0].Value) != "web" {
		t.Errorf("tags of the response = %+v, want those of the request", out.Tags)
	}
}

// DeleteTags with an empty value removes a tag only if its value is empty.
func TestEC2_DeleteTags_EmptyValue(t *testing.T) {
	client := newEC2Client(t)
	vpcID := newTestVpc(t, client, "10.70.0.0/16")

	if _, err := client.CreateTags(t.Context(), &ec2.CreateTagsInput{
		Resources: []string{vpcID}, Tags: tags("blank", "", "keep", "v"),
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.DeleteTags(t.Context(), &ec2.DeleteTagsInput{
		Resources: []string{vpcID}, Tags: tags("blank", "", "keep", ""),
	}); err != nil {
		t.Fatal(err)
	}

	if got := tagsOf(t, client, vpcID); got != "keep=v" {
		t.Errorf("tags = %q, want %q", got, "keep=v")
	}
}

// CreateTags and DeleteTags that name an unknown resource change nothing, not
// even the resources named before it.
func TestEC2_Tags_UnknownResourceChangesNothing(t *testing.T) {
	client := newEC2Client(t)
	vpcID := newTestVpc(t, client, "10.71.0.0/16")
	resources := []string{vpcID, "vpc-0123456789abcdef0"}

	if _, err := client.CreateTags(t.Context(), &ec2.CreateTagsInput{
		Resources: resources, Tags: tags("a", "1"),
	}); err == nil {
		t.Error("CreateTags with an unknown resource succeeded")
	}

	if got := tagsOf(t, client, vpcID); got != "" {
		t.Errorf("tags after the refused CreateTags = %q, want none", got)
	}

	if _, err := client.CreateTags(t.Context(), &ec2.CreateTagsInput{
		Resources: []string{vpcID}, Tags: tags("b", "2"),
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.DeleteTags(t.Context(), &ec2.DeleteTagsInput{Resources: resources}); err == nil {
		t.Error("DeleteTags with an unknown resource succeeded")
	}

	if got := tagsOf(t, client, vpcID); !strings.Contains(got, "b=2") {
		t.Errorf("tags after the refused DeleteTags = %q, want them kept", got)
	}
}
