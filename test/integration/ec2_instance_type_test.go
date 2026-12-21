//go:build integration

package integration

import (
	"slices"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/sivchari/golden"
)

// instanceTypeNames returns the instance types of every page of a
// DescribeInstanceTypes request, in the order they are returned.
func instanceTypeNames(t *testing.T, client *ec2.Client, input *ec2.DescribeInstanceTypesInput) []string {
	t.Helper()

	var names []string

	pages := ec2.NewDescribeInstanceTypesPaginator(client, input)
	for pages.HasMorePages() {
		page, err := pages.NextPage(t.Context())
		if err != nil {
			t.Fatal(err)
		}

		for _, it := range page.InstanceTypes {
			names = append(names, string(it.InstanceType))
		}
	}

	return names
}

func filter(name string, values ...string) types.Filter {
	return types.Filter{Name: aws.String(name), Values: values}
}

func TestEC2_DescribeInstanceTypes(t *testing.T) {
	client := newEC2Client(t)

	// One type of each shape: burstable x86 on the Nitro system, a Xen type
	// without EBS optimization, a Graviton type, and a compute type that a
	// Nitro Enclave can run on.
	out, err := client.DescribeInstanceTypes(t.Context(), &ec2.DescribeInstanceTypesInput{
		InstanceTypes: []types.InstanceType{"t3.micro", "t2.micro", "t4g.small", "c6i.xlarge"},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), out)
}

func TestEC2_DescribeInstanceTypes_All(t *testing.T) {
	client := newEC2Client(t)

	names := instanceTypeNames(t, client, &ec2.DescribeInstanceTypesInput{})

	if !slices.IsSorted(names) {
		t.Errorf("instance types are not in name order: %v", names)
	}

	golden.New(t).Assert(t.Name(), names)
}

func TestEC2_DescribeInstanceTypes_Filters(t *testing.T) {
	client := newEC2Client(t)

	cases := map[string][]types.Filter{
		"xen":       {filter("hypervisor", "xen")},
		"arm_burst": {filter("processor-info.supported-architecture", "arm64"), filter("burstable-performance-supported", "true")},
		"wildcard":  {filter("instance-type", "m6*.large", "c5.l?rge")},
		"vcpus":     {filter("vcpu-info.default-vcpus", "16"), filter("memory-info.size-in-mib", "32768", "65536")},
		"threads":   {filter("vcpu-info.valid-threads-per-core", "1,2"), filter("current-generation", "true"), filter("instance-type", "c6i.*")},
		"ebs_bw":    {filter("ebs-info.ebs-optimized-info.baseline-bandwidth-in-mbps", "87", "174")},
		"free_tier": {filter("free-tier-eligible", "true")},
		"enclaves":  {filter("nitro-enclaves-support", "supported"), filter("instance-type", "m5.*")},
		"no_match":  {filter("instance-storage-supported", "true")},
		"tpm":       {filter("nitro-tpm-support", "unsupported")},
	}

	result := make(map[string][]string, len(cases))
	for name, filters := range cases {
		result[name] = instanceTypeNames(t, client, &ec2.DescribeInstanceTypesInput{Filters: filters})
	}

	golden.New(t).Assert(t.Name(), result)

	// A filter and a name together narrow each other.
	out, err := client.DescribeInstanceTypes(t.Context(), &ec2.DescribeInstanceTypesInput{
		InstanceTypes: []types.InstanceType{"t3.micro", "t2.micro"},
		Filters:       []types.Filter{filter("hypervisor", "nitro")},
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(out.InstanceTypes) != 1 || out.InstanceTypes[0].InstanceType != "t3.micro" {
		t.Errorf("instance types = %+v, want only t3.micro", out.InstanceTypes)
	}
}

func TestEC2_DescribeInstanceTypes_Pagination(t *testing.T) {
	client := newEC2Client(t)

	first, err := client.DescribeInstanceTypes(t.Context(), &ec2.DescribeInstanceTypesInput{MaxResults: aws.Int32(5)})
	if err != nil {
		t.Fatal(err)
	}

	if len(first.InstanceTypes) != 5 || first.NextToken == nil {
		t.Fatalf("first page holds %d instance types with token %v, want 5 and a token", len(first.InstanceTypes), first.NextToken)
	}

	var paged []string

	pages := ec2.NewDescribeInstanceTypesPaginator(client, &ec2.DescribeInstanceTypesInput{MaxResults: aws.Int32(7)})
	for pages.HasMorePages() {
		page, err := pages.NextPage(t.Context())
		if err != nil {
			t.Fatal(err)
		}

		if len(page.InstanceTypes) > 7 {
			t.Fatalf("page holds %d instance types, want at most 7", len(page.InstanceTypes))
		}

		for _, it := range page.InstanceTypes {
			paged = append(paged, string(it.InstanceType))
		}
	}

	if all := instanceTypeNames(t, client, &ec2.DescribeInstanceTypesInput{}); !slices.Equal(paged, all) {
		t.Errorf("paging by 7 returned %v, want %v", paged, all)
	}

	names := make([]string, 0, len(first.InstanceTypes))
	for _, it := range first.InstanceTypes {
		names = append(names, string(it.InstanceType))
	}

	golden.New(t).Assert(t.Name()+"_first_page", names)
}

func TestEC2_DescribeInstanceTypes_Errors(t *testing.T) {
	client := newEC2Client(t)

	cases := map[string]*ec2.DescribeInstanceTypesInput{
		"unknown_type": {InstanceTypes: []types.InstanceType{"t3.micro", "t99.huge"}},
		"unknown_types": {
			InstanceTypes: []types.InstanceType{"x9.large", "t99.huge", "x9.large"},
		},
		"unknown_filter": {Filters: []types.Filter{filter("no-such-filter", "x")}},
		"max_results_low": {
			MaxResults: aws.Int32(4),
		},
		"max_results_high": {
			MaxResults: aws.Int32(101),
		},
		"bad_token": {NextToken: aws.String("%%%")},
	}

	for name, input := range cases {
		_, err := client.DescribeInstanceTypes(t.Context(), input)
		golden.New(t).Assert(t.Name()+"_"+name, asEC2APIError(t, err))
	}
}
