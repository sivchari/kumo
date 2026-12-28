//go:build integration

package integration

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/sivchari/golden"
)

func TestEC2_MonitorInstances(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	id := *runLaunchInstance(t, client, &ec2.RunInstancesInput{
		ImageId:      aws.String("ami-0a1b2c3d4e5f60001"),
		InstanceType: types.InstanceTypeT3Micro,
	}).Instances[0].InstanceId

	if got := describeTestInstance(t, client, id).Monitoring.State; got != types.MonitoringStateDisabled {
		t.Errorf("monitoring = %s, want disabled", got)
	}

	on, err := client.MonitorInstances(ctx, &ec2.MonitorInstancesInput{InstanceIds: []string{id}})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("InstanceId", "ResultMetadata")).Assert(t.Name()+"_monitor", on)

	if got := describeTestInstance(t, client, id).Monitoring.State; got != types.MonitoringStateEnabled {
		t.Errorf("monitoring = %s, want enabled", got)
	}

	off, err := client.UnmonitorInstances(ctx, &ec2.UnmonitorInstancesInput{InstanceIds: []string{id}})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("InstanceId", "ResultMetadata")).Assert(t.Name()+"_unmonitor", off)

	if got := describeTestInstance(t, client, id).Monitoring.State; got != types.MonitoringStateDisabled {
		t.Errorf("monitoring = %s, want disabled", got)
	}

	// Nothing changes unless every instance can be monitored.
	_, err = client.MonitorInstances(ctx, &ec2.MonitorInstancesInput{InstanceIds: []string{id, "i-00000000000000000"}})
	golden.New(t).Assert(t.Name()+"_unknown", asEC2APIError(t, err))

	if got := describeTestInstance(t, client, id).Monitoring.State; got != types.MonitoringStateDisabled {
		t.Errorf("monitoring = %s after a failed request, want disabled", got)
	}

	terminated := runTestInstance(t, client)
	if _, err := client.TerminateInstances(ctx, &ec2.TerminateInstancesInput{InstanceIds: []string{terminated}}); err != nil {
		t.Fatal(err)
	}

	_, err = client.MonitorInstances(ctx, &ec2.MonitorInstancesInput{InstanceIds: []string{terminated}})
	golden.New(t, golden.WithIgnoreFields("Message")).Assert(t.Name()+"_terminated", asEC2APIError(t, err))

	_, err = client.UnmonitorInstances(ctx, &ec2.UnmonitorInstancesInput{InstanceIds: []string{}})
	golden.New(t).Assert(t.Name()+"_no_instance", asEC2APIError(t, err))
}

func TestEC2_InstanceCreditSpecification(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	// T3 launches unlimited, T2 standard, and a request can choose either.
	t3 := *runLaunchInstance(t, client, &ec2.RunInstancesInput{
		ImageId: aws.String("ami-0a1b2c3d4e5f60001"), InstanceType: types.InstanceTypeT3Micro,
	}).Instances[0].InstanceId
	t2 := *runLaunchInstance(t, client, &ec2.RunInstancesInput{
		ImageId: aws.String("ami-0a1b2c3d4e5f60001"), InstanceType: types.InstanceTypeT2Micro,
	}).Instances[0].InstanceId
	chosen := *runLaunchInstance(t, client, &ec2.RunInstancesInput{
		ImageId: aws.String("ami-0a1b2c3d4e5f60001"), InstanceType: types.InstanceTypeT3Small,
		CreditSpecification: &types.CreditSpecificationRequest{CpuCredits: aws.String("standard")},
	}).Instances[0].InstanceId
	fixed := *runLaunchInstance(t, client, &ec2.RunInstancesInput{
		ImageId: aws.String("ami-0a1b2c3d4e5f60001"), InstanceType: types.InstanceTypeM6iLarge,
	}).Instances[0].InstanceId

	out, err := client.DescribeInstanceCreditSpecifications(ctx, &ec2.DescribeInstanceCreditSpecificationsInput{
		InstanceIds: []string{t3, t2, chosen},
	})
	if err != nil {
		t.Fatal(err)
	}

	got := map[string]string{}
	for _, spec := range out.InstanceCreditSpecifications {
		got[*spec.InstanceId] = *spec.CpuCredits
	}

	want := map[string]string{t3: "unlimited", t2: "standard", chosen: "standard"}
	for id, credits := range want {
		if got[id] != credits {
			t.Errorf("credits of %s = %q, want %q", id, got[id], credits)
		}
	}

	// Without IDs only the instances running unlimited are listed.
	all, err := client.DescribeInstanceCreditSpecifications(ctx, &ec2.DescribeInstanceCreditSpecificationsInput{})
	if err != nil {
		t.Fatal(err)
	}

	listed := map[string]bool{}
	for _, spec := range all.InstanceCreditSpecifications {
		listed[*spec.InstanceId] = true
	}

	if !listed[t3] || listed[t2] || listed[chosen] || listed[fixed] {
		t.Errorf("unlimited instances = %v, want %s alone of the four", listed, t3)
	}

	filtered, err := client.DescribeInstanceCreditSpecifications(ctx, &ec2.DescribeInstanceCreditSpecificationsInput{
		Filters: []types.Filter{filter("instance-id", "i-00000000000000000")},
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(filtered.InstanceCreditSpecifications) != 0 {
		t.Errorf("credit specifications of an unknown instance = %+v, want none", filtered.InstanceCreditSpecifications)
	}

	modified, err := client.ModifyInstanceCreditSpecification(ctx, &ec2.ModifyInstanceCreditSpecificationInput{
		InstanceCreditSpecifications: []types.InstanceCreditSpecificationRequest{
			{InstanceId: aws.String(t3), CpuCredits: aws.String("standard")},
			{InstanceId: aws.String(fixed), CpuCredits: aws.String("unlimited")},
			{InstanceId: aws.String("i-00000000000000000"), CpuCredits: aws.String("unlimited")},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("InstanceId", "Message", "ResultMetadata")).Assert(t.Name()+"_modify", modified)

	after, err := client.DescribeInstanceCreditSpecifications(ctx, &ec2.DescribeInstanceCreditSpecificationsInput{
		InstanceIds: []string{t3},
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(after.InstanceCreditSpecifications) != 1 || aws.ToString(after.InstanceCreditSpecifications[0].CpuCredits) != "standard" {
		t.Errorf("credits after the change = %+v, want standard", after.InstanceCreditSpecifications)
	}

	cases := map[string]*ec2.DescribeInstanceCreditSpecificationsInput{
		"not_burstable":   {InstanceIds: []string{fixed}},
		"unknown":         {InstanceIds: []string{"i-00000000000000000"}},
		"unknown_filter":  {Filters: []types.Filter{filter("nope", "x")}},
		"ids_with_max":    {InstanceIds: []string{t3}, MaxResults: aws.Int32(5)},
		"max_results_low": {MaxResults: aws.Int32(4)},
	}

	for name, input := range cases {
		_, err := client.DescribeInstanceCreditSpecifications(ctx, input)
		golden.New(t, golden.WithIgnoreFields("Message")).Assert(t.Name()+"_describe_"+name, asEC2APIError(t, err))
	}

	_, err = client.ModifyInstanceCreditSpecification(ctx, &ec2.ModifyInstanceCreditSpecificationInput{
		InstanceCreditSpecifications: []types.InstanceCreditSpecificationRequest{
			{InstanceId: aws.String(t3), CpuCredits: aws.String("burst")},
		},
	})
	golden.New(t).Assert(t.Name()+"_modify_value", asEC2APIError(t, err))

	_, err = client.ModifyInstanceCreditSpecification(ctx, &ec2.ModifyInstanceCreditSpecificationInput{
		InstanceCreditSpecifications: []types.InstanceCreditSpecificationRequest{},
	})
	golden.New(t).Assert(t.Name()+"_modify_empty", asEC2APIError(t, err))
}

func TestEC2_ModifyInstanceMetadataOptions(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	id := *runLaunchInstance(t, client, &ec2.RunInstancesInput{
		ImageId: aws.String("ami-0a1b2c3d4e5f60001"), InstanceType: types.InstanceTypeT3Micro,
	}).Instances[0].InstanceId

	before := describeTestInstance(t, client, id).MetadataOptions
	golden.New(t).Assert(t.Name()+"_defaults", before)

	out, err := client.ModifyInstanceMetadataOptions(ctx, &ec2.ModifyInstanceMetadataOptionsInput{
		InstanceId:              aws.String(id),
		HttpTokens:              types.HttpTokensStateRequired,
		HttpPutResponseHopLimit: aws.Int32(4),
		InstanceMetadataTags:    types.InstanceMetadataTagsStateEnabled,
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("InstanceId", "ResultMetadata")).Assert(t.Name()+"_modify", out)

	// The options the request leaves out keep their values.
	after := describeTestInstance(t, client, id).MetadataOptions
	golden.New(t).Assert(t.Name()+"_applied", after)

	for _, input := range []*ec2.ModifyInstanceMetadataOptionsInput{
		{InstanceId: aws.String(id), HttpEndpoint: types.InstanceMetadataEndpointStateDisabled},
		{InstanceId: aws.String(id), HttpTokens: types.HttpTokensStateOptional},
	} {
		if _, err := client.ModifyInstanceMetadataOptions(ctx, input); err != nil {
			t.Fatal(err)
		}
	}

	if got := describeTestInstance(t, client, id).MetadataOptions.HttpEndpoint; got != types.InstanceMetadataEndpointStateDisabled {
		t.Errorf("endpoint after a change of the tokens = %q, want it to stay disabled", got)
	}

	cases := map[string]*ec2.ModifyInstanceMetadataOptionsInput{
		"unknown_instance": {InstanceId: aws.String("i-00000000000000000"), HttpTokens: types.HttpTokensStateRequired},
		"no_instance":      {InstanceId: aws.String(""), HttpTokens: types.HttpTokensStateRequired},
		"tokens":           {InstanceId: aws.String(id), HttpTokens: types.HttpTokensState("maybe")},
		"hop_limit":        {InstanceId: aws.String(id), HttpPutResponseHopLimit: aws.Int32(0)},
		"hop_limit_high":   {InstanceId: aws.String(id), HttpPutResponseHopLimit: aws.Int32(65)},
		"endpoint":         {InstanceId: aws.String(id), HttpEndpoint: types.InstanceMetadataEndpointState("sideways")},
	}

	for name, input := range cases {
		_, err := client.ModifyInstanceMetadataOptions(ctx, input)
		golden.New(t, golden.WithIgnoreFields("Message")).Assert(t.Name()+"_"+name, asEC2APIError(t, err))
	}
}
