//go:build integration

package integration

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/sivchari/golden"
)

const (
	describeRunTag = "kumo-describe-run"
	// testAccountID is the account every resource of kumo belongs to.
	testAccountID = "000000000000"
)

// describeRun is the resources a Describe filter test selects from, known by an
// alias so that results read the same on every run.
type describeRun struct {
	client  *ec2.Client
	id      string
	aliases map[string]string
}

func newDescribeRun(t *testing.T) *describeRun {
	t.Helper()

	return &describeRun{
		client:  newEC2Client(t),
		id:      fmt.Sprintf("%s-%d", t.Name(), time.Now().UnixNano()),
		aliases: map[string]string{},
	}
}

// tags are the tags a resource of the run is created with.
func (d *describeRun) tags(resource types.ResourceType, alias, env string) []types.TagSpecification {
	return []types.TagSpecification{{
		ResourceType: resource,
		Tags:         append(nameAndEnv(alias, env), types.Tag{Key: aws.String(describeRunTag), Value: aws.String(d.id)}),
	}}
}

// add remembers the resource id by alias and returns it.
func (d *describeRun) add(id *string, alias string) string {
	d.aliases[aws.ToString(id)] = alias

	return aws.ToString(id)
}

// scope is the filter that limits a description to the run's resources.
func (d *describeRun) scope() types.Filter { return filter("tag:"+describeRunTag, d.id) }

// names returns the sorted aliases of the ids.
func (d *describeRun) names(ids []string) []string {
	names := make([]string, 0, len(ids))
	for _, id := range ids {
		names = append(names, d.aliases[id])
	}

	slices.Sort(names)

	return names
}

// selected describes the run's resources once for every case and returns the
// aliases each case selects.
func (d *describeRun) selected(t *testing.T, cases map[string][]types.Filter, describe func([]types.Filter) ([]string, error)) map[string][]string {
	t.Helper()

	got := make(map[string][]string, len(cases))

	for name, filters := range cases {
		ids, err := describe(append([]types.Filter{d.scope()}, filters...))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}

		got[name] = d.names(ids)
	}

	return got
}

// describedPages is what walking every page of a description returns.
type describedPages struct {
	Sizes []int
	Names []string
}

// pages reads a description page by page.
func (d *describeRun) pages(t *testing.T, more func() bool, next func(context.Context) ([]string, error)) describedPages {
	t.Helper()

	var (
		out describedPages
		all []string
	)

	for more() {
		ids, err := next(t.Context())
		if err != nil {
			t.Fatal(err)
		}

		out.Sizes = append(out.Sizes, len(ids))
		all = append(all, ids...)
	}

	out.Names = d.names(all)

	return out
}

// createVpc creates a VPC of the run.
func (d *describeRun) createVpc(t *testing.T, alias, env, cidr string) string {
	t.Helper()

	out, err := d.client.CreateVpc(t.Context(), &ec2.CreateVpcInput{
		CidrBlock:         aws.String(cidr),
		TagSpecifications: d.tags(types.ResourceTypeVpc, alias, env),
	})
	if err != nil {
		t.Fatal(err)
	}

	id := d.add(out.Vpc.VpcId, alias)

	t.Cleanup(func() {
		_, _ = d.client.DeleteVpc(context.Background(), &ec2.DeleteVpcInput{VpcId: aws.String(id)})
	})

	return id
}

func TestEC2_DescribeVpcs_Filters(t *testing.T) {
	d := newDescribeRun(t)
	blue := d.createVpc(t, "blue", "prod", "10.81.0.0/16")
	red := d.createVpc(t, "red", "dev", "10.82.0.0/16")
	d.createVpc(t, "green", "dev", "10.93.0.0/16")

	cases := map[string][]types.Filter{
		"vpc-id":                            {filter("vpc-id", blue)},
		"values are ORed":                   {filter("vpc-id", blue, red)},
		"filters are ANDed":                 {filter("tag-value", "dev"), filter("cidr", "10.82.0.0/16")},
		"cidr":                              {filter("cidr", "10.81.0.0/16")},
		"cidr-block wildcard":               {filter("cidr-block", "10.8?.0.0/16")},
		"cidrBlock":                         {filter("cidrBlock", "10.93.0.0/16")},
		"cidr-block-association.cidr-block": {filter("cidr-block-association.cidr-block", "10.82.0.0/16")},
		"cidr-block-association.state":      {filter("cidr-block-association.state", "associated")},
		"is-default":                        {filter("is-default", "true")},
		"isDefault":                         {filter("isDefault", "false")},
		"owner-id":                          {filter("owner-id", testAccountID)},
		"state":                             {filter("state", "pending")},
		"tag:Name":                          {filter("tag:Name", "gr*")},
		"tag-key":                           {filter("tag-key", "env")},
		"tag-value":                         {filter("tag-value", "prod")},
		"unmodelled dhcp-options-id":        {filter("dhcp-options-id", "*")},
	}

	got := d.selected(t, cases, func(filters []types.Filter) ([]string, error) {
		out, err := d.client.DescribeVpcs(t.Context(), &ec2.DescribeVpcsInput{Filters: filters})
		if err != nil {
			return nil, err
		}

		ids := make([]string, 0, len(out.Vpcs))
		for _, v := range out.Vpcs {
			ids = append(ids, aws.ToString(v.VpcId))
		}

		return ids, nil
	})

	golden.New(t).Assert(t.Name()+"_matches", got)
}

func TestEC2_DescribeVpcs_FilterErrors(t *testing.T) {
	client := newEC2Client(t)

	inputs := map[string]*ec2.DescribeVpcsInput{
		"unknown filter":       {Filters: []types.Filter{filter("no-such-filter", "x")}},
		"tag without a key":    {Filters: []types.Filter{filter("tag:", "x")}},
		"MaxResults below 5":   {MaxResults: aws.Int32(4)},
		"unreadable NextToken": {NextToken: aws.String("***")},
	}

	got := map[string]ec2APIError{}

	for name, input := range inputs {
		_, err := client.DescribeVpcs(t.Context(), input)
		got[name] = asEC2APIError(t, err)
	}

	golden.New(t).Assert(t.Name()+"_errors", got)
}

func TestEC2_DescribeVpcs_Pagination(t *testing.T) {
	d := newDescribeRun(t)
	for i := range 6 {
		d.createVpc(t, fmt.Sprintf("vpc-%d", i), "dev", fmt.Sprintf("10.%d.0.0/16", 100+i))
	}

	pager := ec2.NewDescribeVpcsPaginator(d.client,
		&ec2.DescribeVpcsInput{Filters: []types.Filter{d.scope()}},
		func(o *ec2.DescribeVpcsPaginatorOptions) { o.Limit = 5 })

	got := d.pages(t, pager.HasMorePages, func(ctx context.Context) ([]string, error) {
		out, err := pager.NextPage(ctx)
		if err != nil {
			return nil, err
		}

		ids := make([]string, 0, len(out.Vpcs))
		for _, v := range out.Vpcs {
			ids = append(ids, aws.ToString(v.VpcId))
		}

		return ids, nil
	})

	golden.New(t).Assert(t.Name()+"_pages", got)
}
