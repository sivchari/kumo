//go:build integration

package integration

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudcontrol"
	"github.com/sivchari/golden"
)

// cloudControlError is the error of one operation on a resource that does not
// exist.
type cloudControlError struct {
	TypeName  string
	Operation string
	Error     ec2APIError
}

// Every resource type answers ResourceNotFoundException for a resource that
// does not exist.
func TestCloudControl_MissingResource(t *testing.T) {
	client := newCloudControlClient(t)
	ctx := t.Context()
	resources := []struct{ typeName, identifier string }{
		{"AWS::EC2::VPC", "vpc-00000000000000000"},
		{"AWS::EC2::Subnet", "subnet-00000000000000000"},
		{"AWS::IAM::Role", "kumo-cloudcontrol-missing-role"},
		{"AWS::S3::Bucket", "kumo-cloudcontrol-missing-bucket"},
	}

	var got []cloudControlError

	for _, resource := range resources {
		typeName, identifier := aws.String(resource.typeName), aws.String(resource.identifier)

		_, getErr := client.GetResource(ctx, &cloudcontrol.GetResourceInput{
			TypeName: typeName, Identifier: identifier,
		})
		_, updateErr := client.UpdateResource(ctx, &cloudcontrol.UpdateResourceInput{
			TypeName: typeName, Identifier: identifier, PatchDocument: aws.String("[]"),
		})
		_, deleteErr := client.DeleteResource(ctx, &cloudcontrol.DeleteResourceInput{
			TypeName: typeName, Identifier: identifier,
		})

		got = append(got,
			cloudControlError{resource.typeName, "GetResource", asEC2APIError(t, getErr)},
			cloudControlError{resource.typeName, "UpdateResource", asEC2APIError(t, updateErr)},
			cloudControlError{resource.typeName, "DeleteResource", asEC2APIError(t, deleteErr)},
		)
	}

	golden.New(t).Assert(t.Name(), got)
}
