//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/route53resolver"
	"github.com/sivchari/golden"
)

// cliResolverID returns the Id of the resource that the CLI printed under name.
func cliResolverID(t *testing.T, out []byte, name string) string {
	t.Helper()

	resource, _ := decodeCLIJSON(t, out)[name].(map[string]any)

	id, _ := resource["Id"].(string)
	if id == "" {
		t.Fatalf("no %s Id in %s", name, out)
	}

	return id
}

// The nested parameters take the shorthand or JSON of the AWS CLI, and a list
// prints what its pages hold.
func TestCLI_Route53Resolver_EndpointAndRule(t *testing.T) {
	client := newRoute53ResolverClient(t)

	endpointID := cliResolverID(t, runCLI(t, "route53resolver", "create-resolver-endpoint",
		"--creator-request-id", uniqueName("cli-resolver-endpoint"),
		"--direction", "OUTBOUND",
		"--security-group-ids", "sg-1",
		"--ip-addresses", "SubnetId=subnet-1", "--ip-addresses", "SubnetId=subnet-2",
	), "ResolverEndpoint")

	t.Cleanup(func() {
		_, _ = client.DeleteResolverEndpoint(context.Background(), &route53resolver.DeleteResolverEndpointInput{
			ResolverEndpointId: aws.String(endpointID),
		})
	})

	ruleID := cliResolverID(t, runCLI(t, "route53resolver", "create-resolver-rule",
		"--creator-request-id", uniqueName("cli-resolver-rule"),
		"--rule-type", "FORWARD",
		"--domain-name", "cli.example.com",
		"--resolver-endpoint-id", endpointID,
		"--target-ips", "Ip=10.0.0.1,Port=53",
	), "ResolverRule")

	t.Cleanup(func() {
		_, _ = client.DeleteResolverRule(context.Background(), &route53resolver.DeleteResolverRuleInput{
			ResolverRuleId: aws.String(ruleID),
		})
	})

	rule := runCLI(t, "route53resolver", "update-resolver-rule", "--resolver-rule-id", ruleID,
		"--config", `{"Name":"cli","TargetIps":[{"Ip":"10.0.0.2","Port":5353}]}`)
	runCLI(t, "route53resolver", "associate-resolver-endpoint-ip-address",
		"--resolver-endpoint-id", endpointID, "--ip-address", "SubnetId=subnet-3,Ip=10.0.9.9")
	endpoint := runCLI(t, "route53resolver", "update-resolver-endpoint",
		"--resolver-endpoint-id", endpointID, "--rni-enhanced-metrics-enabled")
	addresses := runCLI(t, "route53resolver", "list-resolver-endpoint-ip-addresses", "--resolver-endpoint-id", endpointID)

	golden.New(t, golden.WithIgnoreFields("Id", "Arn", "IpId", "CreationTime", "ModificationTime",
		"ResolverEndpointId", "CreatorRequestId", "HostVPCId", "ResultMetadata")).Assert(t.Name(), map[string]any{
		"rule":      decodeCLIJSON(t, rule),
		"endpoint":  decodeCLIJSON(t, endpoint),
		"addresses": decodeCLIJSON(t, addresses),
	})
}
