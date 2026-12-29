//go:build integration

package integration

import (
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
