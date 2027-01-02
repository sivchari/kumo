// Package cognito provides AWS Cognito Identity Provider service emulation.
package cognito

import (
	"cmp"
	"context"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
)

// attributeDataTypeString is the Cognito schema AttributeDataType value for
// a string-typed standard attribute (sub, name, email, ...).
const attributeDataTypeString = "String"

// Standard Cognito user attribute names. Cognito maps these attributes into
// the ID token under the same names, so they double as JWT claim names.
const (
	attrNameSub         = "sub"
	attrNameEmail       = "email"
	attrNamePhoneNumber = "phone_number"
	// verifiedSuffix follows the name of an attribute in the name of the one
	// that says whether it has been verified.
	verifiedSuffix = "_verified"
)

// handlerFunc is a type alias for handler functions.
type handlerFunc func(http.ResponseWriter, *http.Request)

// getActionHandlers returns a map of action names to handler functions.
func (s *Service) getActionHandlers() map[string]handlerFunc {
	handlers := map[string]handlerFunc{
		"CreateUserPool":         s.CreateUserPool,
		"UpdateUserPool":         s.UpdateUserPool,
		"DescribeUserPool":       s.DescribeUserPool,
		"ListUserPools":          s.ListUserPools,
		"DeleteUserPool":         s.DeleteUserPool,
		"TagResource":            s.TagResource,
		"UntagResource":          s.UntagResource,
		"ListTagsForResource":    s.ListTagsForResource,
		"AddCustomAttributes":    s.AddCustomAttributes,
		"CreateUserPoolClient":   s.CreateUserPoolClient,
		"DescribeUserPoolClient": s.DescribeUserPoolClient,
		"UpdateUserPoolClient":   s.UpdateUserPoolClient,
		"ListUserPoolClients":    s.ListUserPoolClients,
		"DeleteUserPoolClient":   s.DeleteUserPoolClient,
		"AdminCreateUser":        s.AdminCreateUser,
		"AdminGetUser":           s.AdminGetUser,
		"AdminDeleteUser":        s.AdminDeleteUser,
		"AdminSetUserPassword":   s.AdminSetUserPassword,
		// Operations of an administrator on a user.
		"AdminUserGlobalSignOut": s.AdminUserGlobalSignOut,
		"AdminConfirmSignUp":     s.AdminConfirmSignUp,
		"AdminEnableUser":        s.AdminEnableUser,
		"AdminDisableUser":       s.AdminDisableUser,
		"AdminResetUserPassword": s.AdminResetUserPassword,
		// Domain operations.
		"CreateUserPoolDomain":   s.CreateUserPoolDomain,
		"DescribeUserPoolDomain": s.DescribeUserPoolDomain,
		"UpdateUserPoolDomain":   s.UpdateUserPoolDomain,
		"DeleteUserPoolDomain":   s.DeleteUserPoolDomain,
		// Group operations.
		"CreateGroup":              s.CreateGroup,
		"GetGroup":                 s.GetGroup,
		"UpdateGroup":              s.UpdateGroup,
		"DeleteGroup":              s.DeleteGroup,
		"ListGroups":               s.ListGroups,
		"AdminAddUserToGroup":      s.AdminAddUserToGroup,
		"AdminRemoveUserFromGroup": s.AdminRemoveUserFromGroup,
		"AdminListGroupsForUser":   s.AdminListGroupsForUser,
		"ListUsersInGroup":         s.ListUsersInGroup,
		// Attribute operations.
		"AdminUpdateUserAttributes":   s.AdminUpdateUserAttributes,
		"AdminDeleteUserAttributes":   s.AdminDeleteUserAttributes,
		"UpdateUserAttributes":        s.UpdateUserAttributes,
		"DeleteUserAttributes":        s.DeleteUserAttributes,
		"ListUsers":                   s.ListUsers,
		"SignUp":                      s.SignUp,
		"ConfirmSignUp":               s.ConfirmSignUp,
		"InitiateAuth":                s.InitiateAuth,
		"AdminInitiateAuth":           s.AdminInitiateAuth,
		"GetTokensFromRefreshToken":   s.GetTokensFromRefreshToken,
		"RespondToAuthChallenge":      s.RespondToAuthChallenge,
		"AdminRespondToAuthChallenge": s.AdminRespondToAuthChallenge,
		"GetUserPoolMfaConfig":        s.GetUserPoolMfaConfig,
		"SetUserPoolMfaConfig":        s.SetUserPoolMfaConfig,
	}
	maps.Copy(handlers, s.ownAccountHandlers())

	return handlers
}

// ownAccountHandlers returns the handlers of the operations with which users
// look after their own account.
func (s *Service) ownAccountHandlers() map[string]handlerFunc {
	return map[string]handlerFunc{
		"GetUser":                          s.GetUser,
		"DeleteUser":                       s.DeleteUser,
		"ChangePassword":                   s.ChangePassword,
		"ForgotPassword":                   s.ForgotPassword,
		"ConfirmForgotPassword":            s.ConfirmForgotPassword,
		"ResendConfirmationCode":           s.ResendConfirmationCode,
		"GetUserAttributeVerificationCode": s.GetUserAttributeVerificationCode,
		"VerifyUserAttribute":              s.VerifyUserAttribute,
		"GlobalSignOut":                    s.GlobalSignOut,
		"RevokeToken":                      s.RevokeToken,
	}
}

// DispatchAction dispatches the request to the appropriate handler.
func (s *Service) DispatchAction(w http.ResponseWriter, r *http.Request) {
	target := r.Header.Get("X-Amz-Target")
	action := strings.TrimPrefix(target, "AWSCognitoIdentityProviderService.")

	handlers := s.getActionHandlers()
	if handler, ok := handlers[action]; ok {
		handler(w, r)

		return
	}

	writeError(w, "InvalidAction", "The action "+action+" is not valid for this endpoint.", http.StatusBadRequest)
}

// CreateUserPool handles the CreateUserPool API.
func (s *Service) CreateUserPool(w http.ResponseWriter, r *http.Request) {
	var req CreateUserPoolRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	region, err := extractRegion(r)
	if err != nil {
		writeError(w, "ValidationException", err.Error(), http.StatusBadRequest)

		return
	}

	req.Region = region

	pool, err := s.storage.CreateUserPool(r.Context(), &req)
	if err != nil {
		handleError(w, err)

		return
	}

	resp := &CreateUserPoolResponse{
		UserPool: userPoolToOutput(pool),
	}

	writeResponse(w, resp)
}

// UpdateUserPool handles the UpdateUserPool API. The real AWS response is an
// empty document; Terraform reads the result back with DescribeUserPool.
func (s *Service) UpdateUserPool(w http.ResponseWriter, r *http.Request) {
	var req UpdateUserPoolRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, "ValidationException", "Invalid request body", http.StatusBadRequest)

		return
	}

	if _, err := s.storage.UpdateUserPool(r.Context(), &req); err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &UpdateUserPoolResponse{})
}

// DescribeUserPool handles the DescribeUserPool API.
func (s *Service) DescribeUserPool(w http.ResponseWriter, r *http.Request) {
	var req DescribeUserPoolRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	pool, err := s.storage.GetUserPool(r.Context(), req.UserPoolID)
	if err != nil {
		handleError(w, err)

		return
	}

	resp := &DescribeUserPoolResponse{
		UserPool: userPoolToOutput(pool),
	}

	writeResponse(w, resp)
}

// ListUserPools handles the ListUserPools API.
func (s *Service) ListUserPools(w http.ResponseWriter, r *http.Request) {
	var req ListUserPoolsRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	if req.MaxResults == nil {
		writeError(w, errInvalidParameter, "MaxResults is required", http.StatusBadRequest)

		return
	}

	maxResults, ok := pageSize(w, "MaxResults", req.MaxResults, 1)
	if !ok {
		return
	}

	pools, nextToken, err := s.storage.ListUserPools(r.Context(), maxResults, req.NextToken)
	if err != nil {
		handleError(w, err)

		return
	}

	outputs := make([]UserPoolSummary, len(pools))

	for i, pool := range pools {
		outputs[i] = UserPoolSummary{
			ID: pool.ID, Name: pool.Name, Status: string(pool.Status),
			LambdaConfig:     lambdaConfigToOutputOrEmpty(pool.LambdaConfig),
			CreationDate:     float64(pool.CreationDate.Unix()),
			LastModifiedDate: float64(pool.LastModifiedDate.Unix()),
		}
	}

	resp := &ListUserPoolsResponse{
		UserPools: outputs,
		NextToken: nextToken,
	}

	writeResponse(w, resp)
}

// DeleteUserPool handles the DeleteUserPool API.
func (s *Service) DeleteUserPool(w http.ResponseWriter, r *http.Request) {
	var req DeleteUserPoolRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	if err := s.storage.DeleteUserPool(r.Context(), req.UserPoolID); err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &DeleteUserPoolResponse{})
}

// CreateUserPoolClient handles the CreateUserPoolClient API.
func (s *Service) CreateUserPoolClient(w http.ResponseWriter, r *http.Request) {
	var req CreateUserPoolClientRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	client, err := s.storage.CreateUserPoolClient(r.Context(), &req)
	if err != nil {
		handleError(w, err)

		return
	}

	resp := &CreateUserPoolClientResponse{
		UserPoolClient: userPoolClientToOutput(client),
	}

	writeResponse(w, resp)
}

// DescribeUserPoolClient handles the DescribeUserPoolClient API.
func (s *Service) DescribeUserPoolClient(w http.ResponseWriter, r *http.Request) {
	var req DescribeUserPoolClientRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	client, err := s.storage.GetUserPoolClient(r.Context(), req.UserPoolID, req.ClientID)
	if err != nil {
		handleError(w, err)

		return
	}

	resp := &DescribeUserPoolClientResponse{
		UserPoolClient: userPoolClientToOutput(client),
	}

	writeResponse(w, resp)
}

// ListUserPoolClients handles the ListUserPoolClients API.
func (s *Service) ListUserPoolClients(w http.ResponseWriter, r *http.Request) {
	var req ListUserPoolClientsRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	maxResults, ok := pageSize(w, "MaxResults", req.MaxResults, 1)
	if !ok {
		return
	}

	clients, nextToken, err := s.storage.ListUserPoolClients(r.Context(), req.UserPoolID, maxResults, req.NextToken)
	if err != nil {
		handleError(w, err)

		return
	}

	outputs := make([]UserPoolClientSummary, len(clients))

	for i, client := range clients {
		outputs[i] = UserPoolClientSummary{
			ClientID: client.ClientID, ClientName: client.ClientName, UserPoolID: client.UserPoolID,
		}
	}

	resp := &ListUserPoolClientsResponse{
		UserPoolClients: outputs,
		NextToken:       nextToken,
	}

	writeResponse(w, resp)
}

// DeleteUserPoolClient handles the DeleteUserPoolClient API.
func (s *Service) DeleteUserPoolClient(w http.ResponseWriter, r *http.Request) {
	var req DeleteUserPoolClientRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	if err := s.storage.DeleteUserPoolClient(r.Context(), req.UserPoolID, req.ClientID); err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &DeleteUserPoolClientResponse{})
}

// AdminCreateUser handles the AdminCreateUser API.
func (s *Service) AdminCreateUser(w http.ResponseWriter, r *http.Request) {
	var req AdminCreateUserRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	user, err := s.storage.AdminCreateUser(r.Context(), &req)
	if err != nil {
		handleError(w, err)

		return
	}

	resp := &AdminCreateUserResponse{
		User: userToOutput(user),
	}

	writeResponse(w, resp)
}

// AdminGetUser handles the AdminGetUser API.
func (s *Service) AdminGetUser(w http.ResponseWriter, r *http.Request) {
	var req AdminGetUserRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	user, err := s.storage.AdminGetUser(r.Context(), req.UserPoolID, req.Username)
	if err != nil {
		handleError(w, err)

		return
	}

	resp := &AdminGetUserResponse{
		Username:             user.Username,
		UserAttributes:       userAttributesOutput(user),
		UserCreateDate:       float64(user.UserCreateDate.Unix()),
		UserLastModifiedDate: float64(user.UserLastModified.Unix()),
		Enabled:              user.Enabled,
		UserStatus:           string(user.UserStatus),
	}

	writeResponse(w, resp)
}

// AdminDeleteUser handles the AdminDeleteUser API.
func (s *Service) AdminDeleteUser(w http.ResponseWriter, r *http.Request) {
	var req AdminDeleteUserRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	if err := s.storage.AdminDeleteUser(r.Context(), req.UserPoolID, req.Username); err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &AdminDeleteUserResponse{})
}

// AdminSetUserPassword handles the AdminSetUserPassword API. It sets the user's
// password and, when Permanent is true, transitions the user to CONFIRMED so
// AdminInitiateAuth can issue signed JWTs. The response is an empty body.
func (s *Service) AdminSetUserPassword(w http.ResponseWriter, r *http.Request) {
	var req AdminSetUserPasswordRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, "ValidationException", "Invalid request body", http.StatusBadRequest)

		return
	}

	if err := s.storage.AdminSetUserPassword(r.Context(), &req); err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &AdminSetUserPasswordResponse{})
}

// ListUsers handles the ListUsers API.
func (s *Service) ListUsers(w http.ResponseWriter, r *http.Request) {
	var req ListUsersRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	// Unlike the other lists, ListUsers documents 0 as a valid Limit.
	limit, ok := pageSize(w, "Limit", req.Limit, 0)
	if !ok {
		return
	}

	users, paginationToken, err := s.storage.ListUsers(r.Context(), req.UserPoolID, limit, req.PaginationToken, req.Filter)
	if err != nil {
		handleError(w, err)

		return
	}

	outputs := make([]UserOutput, len(users))

	for i, user := range users {
		outputs[i] = *userToOutput(user)
		outputs[i].Attributes = requestedAttributes(outputs[i].Attributes, req.AttributesToGet)
	}

	resp := &ListUsersResponse{
		Users:           outputs,
		PaginationToken: paginationToken,
	}

	writeResponse(w, resp)
}

// SignUp handles the SignUp API.
func (s *Service) SignUp(w http.ResponseWriter, r *http.Request) {
	var req SignUpRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	if err := s.checkSignUp(r, &req); err != nil {
		handleError(w, err)

		return
	}

	user, err := s.storage.SignUp(r.Context(), &req)
	if err != nil {
		handleError(w, err)

		return
	}

	pool, err := s.storage.GetUserPool(r.Context(), user.UserPoolID)
	if err != nil {
		handleError(w, err)

		return
	}

	resp := &SignUpResponse{
		UserConfirmed: user.UserStatus == UserStatusConfirmed,
		UserSub:       user.Sub,
	}

	// Only a pool that verifies an address or number by itself sends a code.
	if name := pool.codeAttribute(user.Attributes); name != "" {
		resp.CodeDeliveryDetails = deliveryDetails(name, userAttributeValue(user.Attributes, name))
	}

	writeResponse(w, resp)
}

// ConfirmSignUp handles the ConfirmSignUp API.
func (s *Service) ConfirmSignUp(w http.ResponseWriter, r *http.Request) {
	var req ConfirmSignUpRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	if _, err := s.checkClient(r.Context(), req.ClientID, req.SecretHash, req.Username); err != nil {
		handleError(w, err)

		return
	}

	err := s.storage.ConfirmSignUp(r.Context(), req.ClientID, req.Username, req.ConfirmationCode, req.ForceAliasCreation)
	if err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &ConfirmSignUpResponse{})
}

// GetJWKS serves the User Pool's JWK Set at
// GET /{userPoolId}/.well-known/jwks.json so an Authorizer can verify the
// RS256-signed tokens kumo issues.
func (s *Service) GetJWKS(w http.ResponseWriter, r *http.Request) {
	userPoolID := r.PathValue("userPoolId")

	pub, kid, err := s.storage.SigningPublicKey(r.Context(), userPoolID)

	// This is a document to get and not an operation of the API.
	var svcErr *ServiceError
	if errors.As(err, &svcErr) && svcErr.Code == errUserPoolNotFound {
		writeError(w, svcErr.Code, svcErr.Message, http.StatusNotFound)

		return
	}

	if err != nil {
		handleError(w, err)

		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(buildJWKS(pub, kid))
}

// TokenKey implements service.TokenKeyProvider with the key GetJWKS publishes.
func (s *Service) TokenKey(ctx context.Context, userPoolID string) (*rsa.PublicKey, string, bool) {
	pub, kid, err := s.storage.SigningPublicKey(ctx, userPoolID)
	if err != nil {
		return nil, "", false
	}

	return pub, kid, true
}

// GetOpenIDConfiguration serves what an OpenID Connect library reads to find
// the keys of a pool, at GET /{userPoolId}/.well-known/openid-configuration. It
// names no authorization or token endpoint, since kumo serves neither.
func (s *Service) GetOpenIDConfiguration(w http.ResponseWriter, r *http.Request) {
	userPoolID := r.PathValue("userPoolId")

	if _, err := s.storage.GetUserPool(r.Context(), userPoolID); err != nil {
		writeError(w, errUserPoolNotFound, msgUserPoolNotFound, http.StatusNotFound)

		return
	}

	issuer := buildIssuer(r, userPoolID)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(openIDConfiguration{
		Issuer:                           issuer,
		JWKSURI:                          issuer + "/.well-known/jwks.json",
		ResponseTypesSupported:           []string{"code", "token"},
		SubjectTypesSupported:            []string{"public"},
		IDTokenSigningAlgValuesSupported: []string{signingAlg},
	})
}

// userPoolToOutput converts a UserPool to UserPoolOutput.
//
// Always-populated nested defaults (LambdaConfig, AdminCreateUserConfig,
// AccountRecoverySetting, VerificationMessageTemplate, SchemaAttributes,
// UserPoolTags) match the shape AWS returns for an empty user pool, so
// terraform-provider-aws's resourceUserPoolRead doesn't nil-pointer-panic
// on flatten helpers that assume those nested structs are present.
func userPoolToOutput(pool *UserPool) *UserPoolOutput {
	mfa := pool.MFAConfiguration
	if mfa == "" {
		mfa = "OFF"
	}

	output := &UserPoolOutput{
		ID:                          pool.ID,
		Arn:                         buildUserPoolARN(pool),
		Domain:                      pool.Domain,
		CustomDomain:                pool.CustomDomain,
		Name:                        pool.Name,
		Status:                      string(pool.Status),
		CreationDate:                float64(pool.CreationDate.Unix()),
		LastModifiedDate:            float64(pool.LastModifiedDate.Unix()),
		AutoVerifiedAttributes:      ifNilEmpty(pool.AutoVerifiedAttrs),
		UsernameAttributes:          ifNilEmpty(pool.UsernameAttributes),
		AliasAttributes:             ifNilEmpty(pool.AliasAttributes),
		MfaConfiguration:            mfa,
		LambdaConfig:                lambdaConfigToOutputOrEmpty(pool.LambdaConfig),
		AdminCreateUserConfig:       adminCreateUserConfigToOutput(pool.AdminCreateUserConfig),
		AccountRecoverySetting:      defaultAccountRecoverySetting(),
		VerificationMessageTemplate: defaultVerificationMessageTemplate(),
		SchemaAttributes:            pool.schemaAttributes(),
		UserPoolTags:                map[string]string{},
		EstimatedNumberOfUsers:      0,
		DeletionProtection:          cmp.Or(pool.DeletionProtection, deletionProtectionInactive),
		UserPoolTier:                "ESSENTIALS",
		UsernameConfiguration:       pool.UsernameConfiguration,
	}

	if pool.Tags != nil {
		output.UserPoolTags = pool.Tags
	}

	// Always emit Policies.PasswordPolicy. terraform-provider-aws's
	// resourceUserPoolRead does `userPool.Policies.PasswordPolicy`
	// without a nil-check on Policies, so the field must be present
	// even when no policy was set on the pool.
	if pool.Policies != nil && pool.Policies.PasswordPolicy != nil {
		output.Policies = &UserPoolPoliciesOutput{
			PasswordPolicy: &PasswordPolicyOutput{
				MinimumLength:                 pool.Policies.PasswordPolicy.MinimumLength,
				RequireUppercase:              pool.Policies.PasswordPolicy.RequireUppercase,
				RequireLowercase:              pool.Policies.PasswordPolicy.RequireLowercase,
				RequireNumbers:                pool.Policies.PasswordPolicy.RequireNumbers,
				RequireSymbols:                pool.Policies.PasswordPolicy.RequireSymbols,
				TemporaryPasswordValidityDays: pool.Policies.PasswordPolicy.TemporaryPasswordValidityDays,
			},
		}
	} else {
		output.Policies = defaultUserPoolPolicies()
	}

	if pool.EmailConfiguration != nil {
		output.EmailConfiguration = &EmailConfigurationOutput{
			SourceArn:           pool.EmailConfiguration.SourceArn,
			ReplyToEmailAddress: pool.EmailConfiguration.ReplyToEmailAddress,
			EmailSendingAccount: pool.EmailConfiguration.EmailSendingAccount,
		}
	}

	return output
}

// ifNilEmpty returns an empty slice when s is nil so the JSON encoder
// emits `[]` instead of `null` (terraform's flatten helpers iterate
// without checking for nil and crash on null).
func ifNilEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}

	return s
}

// buildUserPoolARN builds the AWS ARN for the user pool. The region is
// extracted from the pool ID prefix (e.g. "us-east-1_AbcdefGhi"); fall
// back to "us-east-1" if the prefix is missing.
func buildUserPoolARN(pool *UserPool) string {
	region := "us-east-1"
	if i := strings.Index(pool.ID, "_"); i > 0 {
		region = pool.ID[:i]
	}

	return "arn:aws:cognito-idp:" + region + ":" + service.AccountID() + ":userpool/" + pool.ID
}

// lambdaConfigToOutputOrEmpty wraps convertLambdaConfigToOutput, returning
// an empty struct when the input is nil so the field is always present.
func lambdaConfigToOutputOrEmpty(config *LambdaConfig) *LambdaConfigOutput {
	if config == nil {
		return &LambdaConfigOutput{}
	}

	return convertLambdaConfigToOutput(config)
}

// defaultAdminCreateUserConfig returns the AWS-default admin-create-user
// config (allow-only false, no template).
func defaultAdminCreateUserConfig() *AdminCreateUserConfigOutput {
	return &AdminCreateUserConfigOutput{AllowAdminCreateUserOnly: false}
}

// adminCreateUserConfigToOutput echoes the pool's stored admin-create-user
// config so DescribeUserPool reflects the configured value; it falls back to
// the AWS default when the pool has none.
func adminCreateUserConfigToOutput(config *AdminCreateUserConfig) *AdminCreateUserConfigOutput {
	if config == nil {
		return defaultAdminCreateUserConfig()
	}

	return &AdminCreateUserConfigOutput{AllowAdminCreateUserOnly: config.AllowAdminCreateUserOnly}
}

// defaultAccountRecoverySetting returns the AWS-default recovery setting
// (verified_email priority 1).
func defaultAccountRecoverySetting() *AccountRecoverySettingOutput {
	return &AccountRecoverySettingOutput{
		RecoveryMechanisms: []RecoveryMechanismOutput{
			{Priority: 1, Name: "verified_email"},
		},
	}
}

// defaultVerificationMessageTemplate returns the AWS-default verification
// message template (CONFIRM_WITH_CODE, no overrides).
func defaultVerificationMessageTemplate() *VerificationMessageTemplateOutput {
	return &VerificationMessageTemplateOutput{
		DefaultEmailOption: "CONFIRM_WITH_CODE",
	}
}

// defaultUserPoolPolicies returns the policies of a pool that was given none.
func defaultUserPoolPolicies() *UserPoolPoliciesOutput {
	policy := PasswordPolicyOutput(*defaultPasswordPolicy())

	return &UserPoolPoliciesOutput{PasswordPolicy: &policy}
}

// defaultSchemaAttributes returns AWS's default user pool schema (the
// built-in Cognito attributes that exist on every pool).
func defaultSchemaAttributes() []SchemaAttributeOutput {
	return []SchemaAttributeOutput{
		{Name: attrNameSub, AttributeDataType: attributeDataTypeString, Mutable: false, Required: true,
			StringAttributeConstraints: &StringAttributeConstraintsOutput{MinLength: "1", MaxLength: "2048"}},
		{Name: "name", AttributeDataType: attributeDataTypeString, Mutable: true, Required: false,
			StringAttributeConstraints: &StringAttributeConstraintsOutput{MinLength: "0", MaxLength: "2048"}},
		{Name: attrNameEmail, AttributeDataType: attributeDataTypeString, Mutable: true, Required: false,
			StringAttributeConstraints: &StringAttributeConstraintsOutput{MinLength: "0", MaxLength: "2048"}},
	}
}

// convertLambdaConfigToOutput converts LambdaConfig to LambdaConfigOutput.
func convertLambdaConfigToOutput(config *LambdaConfig) *LambdaConfigOutput {
	if config == nil {
		return nil
	}

	return &LambdaConfigOutput{
		PreSignUp:               config.PreSignUp,
		CustomMessage:           config.CustomMessage,
		PostConfirmation:        config.PostConfirmation,
		PreAuthentication:       config.PreAuthentication,
		PostAuthentication:      config.PostAuthentication,
		DefineAuthChallenge:     config.DefineAuthChallenge,
		CreateAuthChallenge:     config.CreateAuthChallenge,
		VerifyAuthChallengeResp: config.VerifyAuthChallengeResp,
		PreTokenGeneration:      config.PreTokenGeneration,
		UserMigration:           config.UserMigration,
	}
}

// userPoolClientToOutput converts a UserPoolClient to UserPoolClientOutput.
func userPoolClientToOutput(client *UserPoolClient) *UserPoolClientOutput {
	return &UserPoolClientOutput{
		ClientID:                        client.ClientID,
		ClientName:                      client.ClientName,
		UserPoolID:                      client.UserPoolID,
		ClientSecret:                    client.ClientSecret,
		CreationDate:                    float64(client.CreationDate.Unix()),
		LastModifiedDate:                float64(client.LastModifiedDate.Unix()),
		RefreshTokenValidity:            client.RefreshTokenValidity,
		AccessTokenValidity:             client.AccessTokenValidity,
		IDTokenValidity:                 client.IDTokenValidity,
		TokenValidityUnits:              client.TokenValidityUnits,
		ExplicitAuthFlows:               client.ExplicitAuthFlows,
		SupportedIdentityProviders:      client.SupportedIdentityProviders,
		CallbackURLs:                    client.CallbackURLs,
		LogoutURLs:                      client.LogoutURLs,
		AllowedOAuthFlows:               client.AllowedOAuthFlows,
		AllowedOAuthScopes:              client.AllowedOAuthScopes,
		AllowedOAuthFlowsUserPoolClient: client.AllowedOAuthFlowsUserPoolClient,
		DefaultRedirectURI:              client.DefaultRedirectURI,
		PreventUserExistenceErrors:      client.PreventUserExistenceErrors,
		EnableTokenRevocation:           client.revokesTokens(),
		AuthSessionValidity:             cmp.Or(client.AuthSessionValidity, defaultAuthSessionMinutes),
		ReadAttributes:                  client.ReadAttributes,
		WriteAttributes:                 client.WriteAttributes,
	}
}

// userToOutput converts a User to UserOutput.
func userToOutput(user *User) *UserOutput {
	return &UserOutput{
		Username:             user.Username,
		Attributes:           userAttributesOutput(user),
		UserCreateDate:       float64(user.UserCreateDate.Unix()),
		UserLastModifiedDate: float64(user.UserLastModified.Unix()),
		Enabled:              user.Enabled,
		UserStatus:           string(user.UserStatus),
	}
}

// userAttributesOutput returns the user's attributes for an API response with
// the immutable "sub" attribute included, as real Cognito does. Tooling reads
// sub from AdminGetUser / ListUsers UserAttributes (e.g. the example seed keys
// DynamoDB permission rows by it), and it must equal the JWT "sub" claim
// (user.Sub).
func userAttributesOutput(user *User) []UserAttributeOutput {
	attrs := convertAttributes(user.Attributes)

	if user.Sub == "" {
		return attrs
	}

	return append([]UserAttributeOutput{{Name: attrNameSub, Value: user.Sub}}, attrs...)
}

// requestedAttributes returns the attributes called one of names, or all of
// them when there are no names.
func requestedAttributes(attributes []UserAttributeOutput, names []string) []UserAttributeOutput {
	if len(names) == 0 {
		return attributes
	}

	return slices.DeleteFunc(attributes, func(a UserAttributeOutput) bool { return !slices.Contains(names, a.Name) })
}

// convertAttributes converts UserAttribute slice to UserAttributeOutput slice.
func convertAttributes(attrs []UserAttribute) []UserAttributeOutput {
	if attrs == nil {
		return nil
	}

	outputs := make([]UserAttributeOutput, len(attrs))

	for i, attr := range attrs {
		outputs[i] = UserAttributeOutput(attr)
	}

	return outputs
}

// writeResponse writes a JSON response.
func writeResponse(w http.ResponseWriter, resp any) {
	w.Header().Set("Content-Type", "application/x-amz-json-1.1")
	w.Header().Set("x-amzn-RequestId", uuid.New().String())
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(resp)
}

// writeError writes an error response.
func writeError(w http.ResponseWriter, code, message string, status int) {
	service.WriteJSONError(w, service.ContentTypeAmzJSON11, code, message, status)
}

// decodeCognitoRequest decodes the JSON request body into req, writing the
// standard Cognito decode-failure error and returning false on failure.
func decodeCognitoRequest(w http.ResponseWriter, r *http.Request, req any) bool {
	if err := json.NewDecoder(r.Body).Decode(req); err != nil {
		writeError(w, "ValidationException", "Invalid request body", http.StatusBadRequest)

		return false
	}

	return true
}

// handleError handles service errors.
func handleError(w http.ResponseWriter, err error) {
	var svcErr *ServiceError
	if errors.As(err, &svcErr) {
		// Cognito answers every mistake of a client with 400.
		writeError(w, svcErr.Code, svcErr.Message, http.StatusBadRequest)

		return
	}

	writeError(w, "InternalServiceError", err.Error(), http.StatusInternalServerError)
}

// GetUserPoolMfaConfig handles the GetUserPoolMfaConfig API.
func (s *Service) GetUserPoolMfaConfig(w http.ResponseWriter, r *http.Request) {
	var req GetUserPoolMfaConfigRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	cfg, err := s.storage.GetUserPoolMfaConfig(r.Context(), req.UserPoolID)
	if err != nil {
		handleError(w, err)

		return
	}

	resp := &GetUserPoolMfaConfigResponse{
		MfaConfiguration: cfg.MfaConfiguration,
	}

	if cfg.SmsMfaConfiguration != nil {
		resp.SmsMfaConfiguration = &SmsMfaConfigurationOutput{
			SmsAuthenticationMessage: cfg.SmsMfaConfiguration.SmsAuthenticationMessage,
			SmsConfiguration:         cfg.SmsMfaConfiguration.SmsConfiguration,
		}
	}

	if cfg.SoftwareTokenMfaConfiguration != nil {
		resp.SoftwareTokenMfaConfiguration = &SoftwareTokenMfaConfigurationOutput{
			Enabled: cfg.SoftwareTokenMfaConfiguration.Enabled,
		}
	}

	writeResponse(w, resp)
}

// SetUserPoolMfaConfig handles the SetUserPoolMfaConfig API.
func (s *Service) SetUserPoolMfaConfig(w http.ResponseWriter, r *http.Request) {
	var req SetUserPoolMfaConfigRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	cfg := &MfaConfig{
		MfaConfiguration: req.MfaConfiguration,
	}

	if req.SmsMfaConfiguration != nil {
		cfg.SmsMfaConfiguration = &SmsMfaConfiguration{
			SmsAuthenticationMessage: req.SmsMfaConfiguration.SmsAuthenticationMessage,
			SmsConfiguration:         req.SmsMfaConfiguration.SmsConfiguration,
		}
	}

	if req.SoftwareTokenMfaConfiguration != nil {
		cfg.SoftwareTokenMfaConfiguration = &SoftwareTokenMfaConfiguration{
			Enabled: req.SoftwareTokenMfaConfiguration.Enabled,
		}
	}

	if err := s.storage.SetUserPoolMfaConfig(r.Context(), req.UserPoolID, cfg); err != nil {
		handleError(w, err)

		return
	}

	resp := &SetUserPoolMfaConfigResponse{
		MfaConfiguration: cmp.Or(cfg.MfaConfiguration, defaultMfaConfiguration),
	}

	if cfg.SmsMfaConfiguration != nil {
		resp.SmsMfaConfiguration = &SmsMfaConfigurationOutput{
			SmsAuthenticationMessage: cfg.SmsMfaConfiguration.SmsAuthenticationMessage,
			SmsConfiguration:         cfg.SmsMfaConfiguration.SmsConfiguration,
		}
	}

	if cfg.SoftwareTokenMfaConfiguration != nil {
		resp.SoftwareTokenMfaConfiguration = &SoftwareTokenMfaConfigurationOutput{
			Enabled: cfg.SoftwareTokenMfaConfiguration.Enabled,
		}
	}

	writeResponse(w, resp)
}

// extractRegion extracts the AWS region from the Authorization header.
// The header format is: AWS4-HMAC-SHA256 Credential=AKID/DATE/REGION/SERVICE/aws4_request, ...
func extractRegion(r *http.Request) (string, error) {
	auth := r.Header.Get("Authorization")

	credIdx := strings.Index(auth, "Credential=")
	if credIdx == -1 {
		return "", errors.New("missing Credential in Authorization header")
	}

	credVal := auth[credIdx+len("Credential="):]
	if commaIdx := strings.Index(credVal, ","); commaIdx != -1 {
		credVal = credVal[:commaIdx]
	}

	// Format: AKID/DATE/REGION/SERVICE/aws4_request
	parts := strings.Split(credVal, "/")
	if len(parts) < 3 {
		return "", errors.New("invalid Credential format in Authorization header")
	}

	return parts[2], nil
}
