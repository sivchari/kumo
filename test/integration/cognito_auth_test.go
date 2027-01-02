//go:build integration

package integration

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cognitoidentityprovider"
	"github.com/aws/aws-sdk-go-v2/service/cognitoidentityprovider/types"
)

func TestCognito_Passwords(t *testing.T) {
	client := newCognitoClient(t)
	ctx := t.Context()
	poolID := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{})
	clientID := createCognitoClientID(t, client, poolID)

	// The administrator gives no temporary password, so nobody knows it.
	createCognitoUser(t, client, poolID, "invited")

	_, err := client.InitiateAuth(ctx, &cognitoidentityprovider.InitiateAuthInput{
		ClientId: aws.String(clientID), AuthFlow: types.AuthFlowTypeUserPasswordAuth,
		AuthParameters: map[string]string{"USERNAME": "invited"},
	})
	assertAPIErrorCode(t, err, "NotAuthorizedException")
}
