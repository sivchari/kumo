//go:build integration

package integration

import (
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cognitoidentityprovider"
	"github.com/aws/aws-sdk-go-v2/service/cognitoidentityprovider/types"
	"github.com/sivchari/golden"
)

// TestCognito_AddCustomAttributes checks that a pool describes the custom
// attributes added to it after those it was created with, and takes a name
// once only.
func TestCognito_AddCustomAttributes(t *testing.T) {
	t.Parallel()

	client := newCognitoClient(t)
	ctx := t.Context()
	poolID := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{
		Schema: []types.SchemaAttributeType{{Name: aws.String("tenant"), AttributeDataType: types.AttributeDataTypeString}},
	})

	add := func(name string, dataType types.AttributeDataType) error {
		_, err := client.AddCustomAttributes(ctx, &cognitoidentityprovider.AddCustomAttributesInput{
			UserPoolId: aws.String(poolID),
			CustomAttributes: []types.SchemaAttributeType{
				{Name: aws.String(name), AttributeDataType: dataType, Mutable: aws.Bool(true)},
			},
		})

		return err
	}

	if err := add("age", types.AttributeDataTypeNumber); err != nil {
		t.Fatal(err)
	}

	assertAPIErrorCode(t, add("tenant", types.AttributeDataTypeString), "InvalidParameterException")

	described, err := client.DescribeUserPool(ctx, &cognitoidentityprovider.DescribeUserPoolInput{UserPoolId: aws.String(poolID)})
	if err != nil {
		t.Fatal(err)
	}

	var custom []types.SchemaAttributeType

	for _, attribute := range described.UserPool.SchemaAttributes {
		if strings.HasPrefix(aws.ToString(attribute.Name), "custom:") {
			custom = append(custom, attribute)
		}
	}

	golden.New(t).Assert(t.Name(), custom)
}
