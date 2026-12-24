//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/sivchari/golden"
)

// describedTags names every tag description by its resource and key, so that
// names can report it.
func (d *describeRun) describedTags(tags []types.TagDescription) []string {
	ids := make([]string, 0, len(tags))

	for _, tag := range tags {
		resource := aws.ToString(tag.ResourceId)
		id := resource + "/" + aws.ToString(tag.Key)
		d.aliases[id] = d.aliases[resource] + "/" + aws.ToString(tag.Key)
		ids = append(ids, id)
	}

	return ids
}

func TestEC2_DescribeTags_Filters(t *testing.T) {
	d := newDescribeRun(t)
	vpcID := d.createVpc(t, "blue", "prod", "10.98.0.0/16")
	subnetID := d.createSubnet(t, "web", "dev", vpcID, "10.98.1.0/24", "us-east-1a")
	run := filter("resource-id", vpcID, subnetID)

	cases := map[string][]types.Filter{
		"resource-id":          {filter("resource-id", vpcID)},
		"resource-type":        {run, filter("resource-type", "subnet")},
		"key":                  {run, filter("key", "env")},
		"key wildcard":         {run, filter("key", "N*")},
		"value":                {run, filter("value", "prod", "web")},
		"filters are ANDed":    {run, filter("key", "Name"), filter("value", "web", "prod")},
		"tag:env":              {run, filter("tag:env", "dev")},
		"tag-key":              {run, filter("tag-key", "Name")},
		"tag-value":            {run, filter("tag-value", "blue")},
		"unknown resource id":  {filter("resource-id", "vpc-0000")},
		"values are ORed":      {run, filter("key", "env", "Name")},
		"resource-type no hit": {run, filter("resource-type", "volume")},
	}

	got := make(map[string][]string, len(cases))

	for name, filters := range cases {
		out, err := d.client.DescribeTags(t.Context(), &ec2.DescribeTagsInput{Filters: filters})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}

		got[name] = d.names(d.describedTags(out.Tags))
	}

	golden.New(t).Assert(t.Name()+"_matches", got)
}

func TestEC2_DescribeTags_FilterErrors(t *testing.T) {
	client := newEC2Client(t)

	inputs := map[string]*ec2.DescribeTagsInput{
		"unknown filter":     {Filters: []types.Filter{filter("resource", "x")}},
		"MaxResults below 5": {MaxResults: aws.Int32(4)},
	}

	got := map[string]ec2APIError{}

	for name, input := range inputs {
		_, err := client.DescribeTags(t.Context(), input)
		got[name] = asEC2APIError(t, err)
	}

	golden.New(t).Assert(t.Name()+"_errors", got)
}

func TestEC2_DescribeTags_Pagination(t *testing.T) {
	d := newDescribeRun(t)
	vpcID := d.createVpc(t, "blue", "prod", "10.99.0.0/16")
	subnetID := d.createSubnet(t, "web", "dev", vpcID, "10.99.1.0/24", "us-east-1a")

	pager := ec2.NewDescribeTagsPaginator(d.client,
		&ec2.DescribeTagsInput{Filters: []types.Filter{filter("resource-id", vpcID, subnetID)}},
		func(o *ec2.DescribeTagsPaginatorOptions) { o.Limit = 5 })

	got := d.pages(t, pager.HasMorePages, func(ctx context.Context) ([]string, error) {
		out, err := pager.NextPage(ctx)
		if err != nil {
			return nil, err
		}

		return d.describedTags(out.Tags), nil
	})

	golden.New(t).Assert(t.Name()+"_pages", got)
}
