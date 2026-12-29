//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudcontrol"
	"github.com/aws/aws-sdk-go-v2/service/cloudcontrol/types"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/smithy-go"
	"github.com/sivchari/golden"
)

func newCloudControlClient(t *testing.T) *cloudcontrol.Client {
	t.Helper()

	return cloudcontrol.NewFromConfig(awsConfig(t), func(o *cloudcontrol.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
	})
}

func TestCloudControl_S3BucketLifecycle(t *testing.T) {
	client := newCloudControlClient(t)
	ctx := t.Context()
	typeName := "AWS::S3::Bucket"
	bucketName := "cloudcontrol-integration-bucket"
	desiredState := `{"BucketName":"cloudcontrol-integration-bucket"}`

	_, _ = client.DeleteResource(context.Background(), &cloudcontrol.DeleteResourceInput{
		TypeName:   aws.String(typeName),
		Identifier: aws.String(bucketName),
	})

	t.Cleanup(func() {
		_, _ = client.DeleteResource(context.Background(), &cloudcontrol.DeleteResourceInput{
			TypeName:   aws.String(typeName),
			Identifier: aws.String(bucketName),
		})
	})

	g := golden.New(t)

	createOutput, err := client.CreateResource(ctx, &cloudcontrol.CreateResourceInput{
		TypeName:     aws.String(typeName),
		DesiredState: aws.String(desiredState),
		ClientToken:  aws.String("cloudcontrol-s3-create"),
	})
	if err != nil {
		t.Fatalf("CreateResource: %v", err)
	}

	if got := aws.ToString(createOutput.ProgressEvent.Identifier); got != bucketName {
		t.Fatalf("CreateResource identifier = %q, want %q", got, bucketName)
	}

	g.Assert(t.Name()+"/create", stableCloudControlProgressEvent(createOutput.ProgressEvent))

	statusOutput, err := client.GetResourceRequestStatus(ctx, &cloudcontrol.GetResourceRequestStatusInput{
		RequestToken: createOutput.ProgressEvent.RequestToken,
	})
	if err != nil {
		t.Fatalf("GetResourceRequestStatus: %v", err)
	}

	g.Assert(t.Name()+"/status", stableCloudControlProgressEvent(statusOutput.ProgressEvent))

	getOutput, err := client.GetResource(ctx, &cloudcontrol.GetResourceInput{
		TypeName:   aws.String(typeName),
		Identifier: aws.String(bucketName),
	})
	if err != nil {
		t.Fatalf("GetResource: %v", err)
	}

	g.Assert(t.Name()+"/get", stableCloudControlResourceDescription(
		aws.ToString(getOutput.TypeName),
		getOutput.ResourceDescription,
	))

	listOutput, err := client.ListResources(ctx, &cloudcontrol.ListResourcesInput{
		TypeName: aws.String(typeName),
	})
	if err != nil {
		t.Fatalf("ListResources: %v", err)
	}

	resource := findCloudControlResource(t, listOutput.ResourceDescriptions, bucketName)
	g.Assert(t.Name()+"/list", stableCloudControlResourceDescription("", &resource))

	deleteOutput, err := client.DeleteResource(ctx, &cloudcontrol.DeleteResourceInput{
		TypeName:    aws.String(typeName),
		Identifier:  aws.String(bucketName),
		ClientToken: aws.String("cloudcontrol-s3-delete"),
	})
	if err != nil {
		t.Fatalf("DeleteResource: %v", err)
	}

	g.Assert(t.Name()+"/delete", stableCloudControlProgressEvent(deleteOutput.ProgressEvent))

	_, err = client.GetResource(ctx, &cloudcontrol.GetResourceInput{
		TypeName:   aws.String(typeName),
		Identifier: aws.String(bucketName),
	})
	if err == nil {
		t.Fatalf("GetResource after delete error = nil")
	}

	var notFound *types.ResourceNotFoundException
	if !errors.As(err, &notFound) {
		t.Fatalf("GetResource after delete error = %T: %v, want ResourceNotFoundException", err, err)
	}
}

// The main route table goes with the VPC, a custom one keeps it from being
// deleted.
func TestCloudControl_DeleteVPCWithRouteTable(t *testing.T) {
	n := &routeNetwork{client: newEC2Client(t)}
	vpcID := n.createVpc(t, "10.80.0.0/16")
	table := n.createRouteTable(t, vpcID)

	client := newCloudControlClient(t)
	input := &cloudcontrol.DeleteResourceInput{
		TypeName:    aws.String("AWS::EC2::VPC"),
		Identifier:  aws.String(vpcID),
		ClientToken: aws.String("cloudcontrol-vpc-delete"),
	}

	_, err := client.DeleteResource(t.Context(), input)

	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("DeleteResource with a route table = %v, want an API error", err)
	}

	golden.New(t).Assert(t.Name()+"_refused", ec2APIError{Code: apiErr.ErrorCode(), Message: apiErr.ErrorMessage()})

	if _, err := n.client.DeleteRouteTable(t.Context(), &ec2.DeleteRouteTableInput{RouteTableId: aws.String(table)}); err != nil {
		t.Fatal(err)
	}

	out, err := client.DeleteResource(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name()+"_status", out.ProgressEvent.OperationStatus)
}

// A subnet with a network interface is refused with the code Cloud Control has
// for a downstream error that no other handler error code describes.
func TestCloudControl_DeleteSubnetInUse(t *testing.T) {
	ec2Client := newEC2Client(t)
	subnetID := createTestSubnet(t, ec2Client, "10.87.0.0/16", "10.87.1.0/24")

	eni, err := ec2Client.CreateNetworkInterface(t.Context(), &ec2.CreateNetworkInterfaceInput{SubnetId: aws.String(subnetID)})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = ec2Client.DeleteNetworkInterface(context.Background(), &ec2.DeleteNetworkInterfaceInput{
			NetworkInterfaceId: eni.NetworkInterface.NetworkInterfaceId,
		})
	})

	_, err = newCloudControlClient(t).DeleteResource(t.Context(), &cloudcontrol.DeleteResourceInput{
		TypeName:   aws.String("AWS::EC2::Subnet"),
		Identifier: aws.String(subnetID),
	})
	golden.New(t).Assert(t.Name(), asEC2APIErrorMasked(t, err, subnetID))
}

// cloudControlVPC returns the properties Cloud Control reports for the VPC.
func cloudControlVPC(t *testing.T, vpcID string) map[string]any {
	t.Helper()

	out, err := newCloudControlClient(t).GetResource(t.Context(), &cloudcontrol.GetResourceInput{
		TypeName: aws.String("AWS::EC2::VPC"), Identifier: aws.String(vpcID),
	})
	if err != nil {
		t.Fatal(err)
	}

	var properties map[string]any
	if err := json.Unmarshal([]byte(aws.ToString(out.ResourceDescription.Properties)), &properties); err != nil {
		t.Fatal(err)
	}

	return properties
}

func TestCloudControl_VPCDefaultSecurityGroup(t *testing.T) {
	client := newEC2Client(t)
	vpcID := newTestVpc(t, client, "10.143.0.0/16")
	want := aws.ToString(defaultSecurityGroup(t, client, vpcID).GroupId)

	if got := cloudControlVPC(t, vpcID)["DefaultSecurityGroup"]; got != want {
		t.Errorf("DefaultSecurityGroup = %v, want %s", got, want)
	}
}

// TestCloudControl_SubnetRequestRegion checks that the default zone of a subnet
// follows the region the Cloud Control request is signed for.
func TestCloudControl_SubnetRequestRegion(t *testing.T) {
	cfg := awsConfig(t)
	cfg.Region = "ap-northeast-1"
	client := cloudcontrol.NewFromConfig(cfg, func(o *cloudcontrol.Options) { o.BaseEndpoint = aws.String(testEndpoint()) })
	vpcID := newTestVpc(t, newEC2Client(t), "10.39.0.0/16")

	out, err := client.CreateResource(t.Context(), &cloudcontrol.CreateResourceInput{
		TypeName:     aws.String("AWS::EC2::Subnet"),
		DesiredState: aws.String(`{"VpcId":"` + vpcID + `","CidrBlock":"10.39.1.0/24"}`),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteResource(context.Background(), &cloudcontrol.DeleteResourceInput{
			TypeName: aws.String("AWS::EC2::Subnet"), Identifier: out.ProgressEvent.Identifier,
		})
	})

	var subnet map[string]any
	if err := json.Unmarshal([]byte(aws.ToString(out.ProgressEvent.ResourceModel)), &subnet); err != nil {
		t.Fatal(err)
	}

	if subnet["AvailabilityZone"] != "ap-northeast-1a" || subnet["AvailabilityZoneId"] != "apne1-az1" {
		t.Errorf("zone = %v %v, want ap-northeast-1a apne1-az1", subnet["AvailabilityZone"], subnet["AvailabilityZoneId"])
	}
}

func TestCloudControl_NetworkAcls(t *testing.T) {
	client := newEC2Client(t)
	vpcID := newTestVpc(t, client, "10.159.0.0/16")
	subnetID := mustCreateSubnetIn(t, client, vpcID, "10.159.1.0/24")
	wantACL := aws.ToString(defaultNetworkAcl(t, client, vpcID).NetworkAclId)
	wantAssociation := aws.ToString(subnetAclAssociation(t, client, subnetID).NetworkAclAssociationId)

	if got := cloudControlVPC(t, vpcID)["DefaultNetworkAcl"]; got != wantACL {
		t.Errorf("DefaultNetworkAcl = %v, want %s", got, wantACL)
	}

	out, err := newCloudControlClient(t).GetResource(t.Context(), &cloudcontrol.GetResourceInput{
		TypeName: aws.String("AWS::EC2::Subnet"), Identifier: aws.String(subnetID),
	})
	if err != nil {
		t.Fatal(err)
	}

	var subnet map[string]any
	if err := json.Unmarshal([]byte(aws.ToString(out.ResourceDescription.Properties)), &subnet); err != nil {
		t.Fatal(err)
	}

	if got := subnet["NetworkAclAssociationId"]; got != wantAssociation {
		t.Errorf("NetworkAclAssociationId = %v, want %s", got, wantAssociation)
	}
}

func findCloudControlResource(
	t *testing.T,
	resources []types.ResourceDescription,
	identifier string,
) types.ResourceDescription {
	t.Helper()

	for _, resource := range resources {
		if aws.ToString(resource.Identifier) == identifier {
			return resource
		}
	}

	t.Fatalf("resource %q not found in ListResources", identifier)

	return types.ResourceDescription{}
}

func stableCloudControlProgressEvent(event *types.ProgressEvent) map[string]any {
	if event == nil {
		return nil
	}

	return map[string]any{
		"ErrorCode":       string(event.ErrorCode),
		"Identifier":      aws.ToString(event.Identifier),
		"Operation":       string(event.Operation),
		"OperationStatus": string(event.OperationStatus),
		"RequestToken":    aws.ToString(event.RequestToken),
		"ResourceModel":   aws.ToString(event.ResourceModel),
		"StatusMessage":   aws.ToString(event.StatusMessage),
		"TypeName":        aws.ToString(event.TypeName),
	}
}

func stableCloudControlResourceDescription(
	typeName string,
	resource *types.ResourceDescription,
) map[string]any {
	if resource == nil {
		return nil
	}

	out := map[string]any{
		"Identifier": aws.ToString(resource.Identifier),
		"Properties": aws.ToString(resource.Properties),
	}

	if typeName != "" {
		out["TypeName"] = typeName
	}

	return out
}
