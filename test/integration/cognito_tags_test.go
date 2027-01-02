//go:build integration

package integration

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cognitoidentityprovider"
	"github.com/sivchari/golden"
)

// TestCognito_Tags checks that the tags of a pool are added to and removed from
// by its ARN, and that the pool describes itself with them.
func TestCognito_Tags(t *testing.T) {
	t.Parallel()

	client := newCognitoClient(t)
	ctx := t.Context()
	poolID := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{
		UserPoolTags: map[string]string{"env": "dev", "team": "a", "cost": "c"},
	})

	described, err := client.DescribeUserPool(ctx, &cognitoidentityprovider.DescribeUserPoolInput{UserPoolId: aws.String(poolID)})
	if err != nil {
		t.Fatal(err)
	}

	arn := described.UserPool.Arn

	if _, err := client.TagResource(ctx, &cognitoidentityprovider.TagResourceInput{
		ResourceArn: arn, Tags: map[string]string{"env": "prod", "owner": "b"},
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.UntagResource(ctx, &cognitoidentityprovider.UntagResourceInput{
		ResourceArn: arn, TagKeys: []string{"team", "absent"},
	}); err != nil {
		t.Fatal(err)
	}

	listed, err := client.ListTagsForResource(ctx, &cognitoidentityprovider.ListTagsForResourceInput{ResourceArn: arn})
	if err != nil {
		t.Fatal(err)
	}

	after, err := client.DescribeUserPool(ctx, &cognitoidentityprovider.DescribeUserPoolInput{UserPoolId: aws.String(poolID)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name(), map[string]any{"listed": listed.Tags, "described": after.UserPool.UserPoolTags})

	_, err = client.ListTagsForResource(ctx, &cognitoidentityprovider.ListTagsForResourceInput{
		ResourceArn: aws.String(aws.ToString(arn) + "x"),
	})
	assertAPIErrorCode(t, err, "ResourceNotFoundException")
}
