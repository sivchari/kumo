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

func TestEC2_DescribeVpcEndpointServices(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	named, err := client.DescribeVpcEndpointServices(ctx, &ec2.DescribeVpcEndpointServicesInput{
		ServiceNames: []string{gatewayEndpointService, interfaceEndpointService},
	})
	if err != nil {
		t.Fatal(err)
	}

	orderedGolden(t, "ResultMetadata").Assert(t.Name()+"_named", named)

	gateways, err := client.DescribeVpcEndpointServices(ctx, &ec2.DescribeVpcEndpointServicesInput{
		Filters: []types.Filter{{Name: aws.String("service-type"), Values: []string{"Gateway"}}},
	})
	if err != nil {
		t.Fatal(err)
	}

	orderedGolden(t).Assert(t.Name()+"_gateway_names", gateways.ServiceNames)
	checkEndpointServicePages(t, client)
}

// checkEndpointServicePages walks all the services a page at a time, which
// returns each once.
func checkEndpointServicePages(t *testing.T, client *ec2.Client) {
	t.Helper()

	all, err := client.DescribeVpcEndpointServices(t.Context(), &ec2.DescribeVpcEndpointServicesInput{})
	if err != nil {
		t.Fatal(err)
	}

	seen := 0
	input := &ec2.DescribeVpcEndpointServicesInput{MaxResults: aws.Int32(100)}

	for {
		page, err := client.DescribeVpcEndpointServices(t.Context(), input)
		if err != nil {
			t.Fatal(err)
		}

		seen += len(page.ServiceDetails)

		if page.NextToken == nil {
			break
		}

		input.NextToken = page.NextToken
	}

	// S3 and DynamoDB are two services of one name each.
	if seen != len(all.ServiceDetails) || seen <= len(all.ServiceNames) {
		t.Errorf("services of all pages = %d, of one call = %d with %d names",
			seen, len(all.ServiceDetails), len(all.ServiceNames))
	}
}

func TestEC2_DescribeVpcEndpointServices_Errors(t *testing.T) {
	client := newEC2Client(t)

	describe := func(input ec2.DescribeVpcEndpointServicesInput) func(context.Context) error {
		return func(ctx context.Context) error {
			_, err := client.DescribeVpcEndpointServices(ctx, &input)

			return err
		}
	}

	tests := map[string]func(context.Context) error{
		"unknown_service": describe(ec2.DescribeVpcEndpointServicesInput{
			ServiceNames: []string{"com.example.service"},
		}),
		"another_region": describe(ec2.DescribeVpcEndpointServicesInput{
			ServiceNames: []string{"com.amazonaws.eu-west-1.ssm"},
		}),
		"unknown_filter": describe(ec2.DescribeVpcEndpointServicesInput{
			Filters: []types.Filter{{Name: aws.String("no-such-filter"), Values: []string{"x"}}},
		}),
		"invalid_token": describe(ec2.DescribeVpcEndpointServicesInput{NextToken: aws.String("!")}),
	}

	// One golden file for the table: a file per subtest would be named after
	// the closure.
	got := make(map[string]ec2APIError, len(tests))
	for name, call := range tests {
		got[name] = asEC2APIError(t, call(t.Context()))
	}

	golden.New(t).Assert(t.Name(), got)
}
