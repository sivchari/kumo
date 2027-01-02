package cognito

import (
	"time"

	"github.com/sivchari/kumo/internal/service"
)

// UserPoolStatus represents the status of a user pool.
type UserPoolStatus string

// User pool statuses.
const (
	UserPoolStatusEnabled  UserPoolStatus = "Enabled"
	UserPoolStatusDisabled UserPoolStatus = "Disabled"
)

// UserStatus represents the status of a user.
type UserStatus string

// User statuses.
const (
	UserStatusUnconfirmed         UserStatus = "UNCONFIRMED"
	UserStatusConfirmed           UserStatus = "CONFIRMED"
	UserStatusArchived            UserStatus = "ARCHIVED"
	UserStatusCompromised         UserStatus = "COMPROMISED"
	UserStatusUnknown             UserStatus = "UNKNOWN"
	UserStatusResetRequired       UserStatus = "RESET_REQUIRED"
	UserStatusForceChangePassword UserStatus = "FORCE_CHANGE_PASSWORD"
)

// AuthFlowType represents the authentication flow type.
type AuthFlowType string

// Authentication flow types.
const (
	AuthFlowUserPasswordAuth      AuthFlowType = "USER_PASSWORD_AUTH"
	AuthFlowUserSRPAuth           AuthFlowType = "USER_SRP_AUTH"
	AuthFlowRefreshTokenAuth      AuthFlowType = "REFRESH_TOKEN_AUTH"
	AuthFlowRefreshToken          AuthFlowType = "REFRESH_TOKEN"
	AuthFlowCustomAuth            AuthFlowType = "CUSTOM_AUTH"
	AuthFlowAdminUserPasswordAuth AuthFlowType = "ADMIN_USER_PASSWORD_AUTH"
	AuthFlowAdminNoSRPAuth        AuthFlowType = "ADMIN_NO_SRP_AUTH"
)

// ChallengeNameType represents the challenge name type.
type ChallengeNameType string

// Challenge name types.
const (
	ChallengeNewPasswordRequired ChallengeNameType = "NEW_PASSWORD_REQUIRED"
	ChallengePasswordVerifier    ChallengeNameType = "PASSWORD_VERIFIER"
	ChallengeSMSMFA              ChallengeNameType = "SMS_MFA"
	ChallengeSoftwareTokenMFA    ChallengeNameType = "SOFTWARE_TOKEN_MFA"
)

// UserPool represents a Cognito user pool.
type UserPool struct {
	ID                    string
	Name                  string
	Status                UserPoolStatus
	CreationDate          time.Time
	LastModifiedDate      time.Time
	Policies              *UserPoolPolicies
	LambdaConfig          *LambdaConfig
	AutoVerifiedAttrs     []string
	UsernameAttributes    []string
	MFAConfiguration      string
	EmailConfiguration    *EmailConfiguration
	AdminCreateUserConfig *AdminCreateUserConfig
	Tags                  map[string]string
	DeletionProtection    string
	UsernameConfiguration *UsernameConfiguration
	AliasAttributes       []string
	// Schema holds the attributes that CreateUserPool declared, as responses
	// give them.
	Schema     []SchemaAttributeOutput
	SigningKey *signingKey // RSA key pair used to sign and publish JWTs (lazily generated)
	// Domain is the prefix of the pool's domain under Cognito's, and
	// CustomDomain its own domain, with the certificate CertificateArn.
	Domain              string
	CustomDomain        string
	CertificateArn      string
	ManagedLoginVersion *int32
}

// UsernameConfiguration says how a pool compares usernames. A pool that was
// given none tells capitals from small letters.
type UsernameConfiguration struct {
	CaseSensitive bool `json:"CaseSensitive"`
}

// AdminCreateUserConfig represents the admin-create-user configuration of a
// user pool. Stored so DescribeUserPool echoes the configured value instead of
// the AWS default, which otherwise makes terraform-provider-aws detect drift on
// allow_admin_create_user_only and call UpdateUserPool on every plan.
type AdminCreateUserConfig struct {
	AllowAdminCreateUserOnly bool
}

// signingKeyJSON is the on-disk representation of a signingKey: the kid plus
// the PKCS#8 DER of the private key (encoding/json renders []byte as base64).
type signingKeyJSON struct {
	KeyID string `json:"kid"`
	DER   []byte `json:"der"`
}

// openIDConfiguration is the discovery document of a pool, with the names that
// OpenID Connect Discovery gives its members.
type openIDConfiguration struct {
	Issuer                           string   `json:"issuer"`
	JWKSURI                          string   `json:"jwks_uri"`
	ResponseTypesSupported           []string `json:"response_types_supported"`
	SubjectTypesSupported            []string `json:"subject_types_supported"`
	IDTokenSigningAlgValuesSupported []string `json:"id_token_signing_alg_values_supported"`
}

// jwkSet is a JWK Set as published at /{userPoolId}/.well-known/jwks.json.
type jwkSet struct {
	Keys []jwk `json:"keys"`
}

// jwk is a single RSA public key in JWK form.
type jwk struct {
	Kty string `json:"kty"`
	Use string `json:"use"`
	Alg string `json:"alg"`
	Kid string `json:"kid"`
	N   string `json:"n"`
	E   string `json:"e"`
}

// UserPoolPolicies represents user pool policies.
type UserPoolPolicies struct {
	PasswordPolicy *PasswordPolicy
}

// PasswordPolicy represents password policy.
type PasswordPolicy struct {
	MinimumLength                 int32
	RequireUppercase              bool
	RequireLowercase              bool
	RequireNumbers                bool
	RequireSymbols                bool
	TemporaryPasswordValidityDays int32
}

// LambdaConfig represents Lambda trigger configuration.
type LambdaConfig struct {
	PreSignUp               string
	CustomMessage           string
	PostConfirmation        string
	PreAuthentication       string
	PostAuthentication      string
	DefineAuthChallenge     string
	CreateAuthChallenge     string
	VerifyAuthChallengeResp string
	PreTokenGeneration      string
	UserMigration           string
}

// EmailConfiguration represents email configuration.
type EmailConfiguration struct {
	SourceArn           string
	ReplyToEmailAddress string
	EmailSendingAccount string
}

// UserPoolClient represents a user pool client.
type UserPoolClient struct {
	ClientID                        string
	ClientName                      string
	UserPoolID                      string
	ClientSecret                    string
	CreationDate                    time.Time
	LastModifiedDate                time.Time
	RefreshTokenValidity            int32
	AccessTokenValidity             int32 // 0 when the client says nothing
	IDTokenValidity                 int32 // 0 when the client says nothing
	TokenValidityUnits              *TokenValidityUnits
	ExplicitAuthFlows               []string
	SupportedIdentityProviders      []string
	CallbackURLs                    []string
	LogoutURLs                      []string
	AllowedOAuthFlows               []string
	AllowedOAuthScopes              []string
	AllowedOAuthFlowsUserPoolClient bool
	DefaultRedirectURI              string
	PreventUserExistenceErrors      string
	EnableTokenRevocation           *bool // nil when the client says nothing
	AuthSessionValidity             int32 // 0 when the client says nothing
	ReadAttributes                  []string
	WriteAttributes                 []string
}

// TokenValidityUnits are the units of the token validity of a client.
type TokenValidityUnits struct {
	AccessToken  string `json:"AccessToken,omitempty"`
	IDToken      string `json:"IdToken,omitempty"`
	RefreshToken string `json:"RefreshToken,omitempty"`
}

// User represents a user in a user pool.
type User struct {
	Username         string
	UserPoolID       string
	Sub              string // stable UUID used as the JWT "sub" claim
	Attributes       []UserAttribute
	UserCreateDate   time.Time
	UserLastModified time.Time
	Enabled          bool
	UserStatus       UserStatus
	Password         string
	MFAOptions       []MFAOption
	// UsernameReplaced is set while the email address or phone number that
	// Username is in the form of has been changed or deleted.
	UsernameReplaced bool
	// ResetExpires is when the code of a password reset that the user asked for
	// stops being good, and zero when they have none.
	ResetExpires time.Time
	// ResetDemanded is set when an administrator reset the password, which
	// tells the status RESET_REQUIRED from what earlier versions saved as it.
	ResetDemanded bool
	// VerificationExpires is when the codes that verify an email address or
	// phone number stop being good, by the name of the attribute.
	VerificationExpires map[string]time.Time
	// Groups are the names of the groups of the user, in order.
	Groups []string
}

// UserAttribute represents a user attribute.
type UserAttribute struct {
	Name  string
	Value string
}

// MFAOption represents an MFA option.
type MFAOption struct {
	DeliveryMedium string
	AttributeName  string
}

// CreateUserPoolRequest is the request for CreateUserPool.
type CreateUserPoolRequest struct {
	UserPoolSettings
	PoolName              string                 `json:"PoolName"`
	UsernameAttributes    []string               `json:"UsernameAttributes,omitempty"`
	UsernameConfiguration *UsernameConfiguration `json:"UsernameConfiguration,omitempty"`
	// Schema is given as responses give it, but with custom attributes named
	// without their prefix.
	Schema          []SchemaAttributeOutput `json:"Schema,omitempty"`
	AliasAttributes []string                `json:"AliasAttributes,omitempty"`
	Region          string                  `json:"-"`
}

// UserPoolSettings are the settings that both CreateUserPool and UpdateUserPool
// give a pool. One that a request leaves out takes its default.
type UserPoolSettings struct {
	Policies               *UserPoolPoliciesInput      `json:"Policies,omitempty"`
	LambdaConfig           *LambdaConfigInput          `json:"LambdaConfig,omitempty"`
	AutoVerifiedAttributes []string                    `json:"AutoVerifiedAttributes,omitempty"`
	MfaConfiguration       string                      `json:"MfaConfiguration,omitempty"`
	EmailConfiguration     *EmailConfigurationInput    `json:"EmailConfiguration,omitempty"`
	AdminCreateUserConfig  *AdminCreateUserConfigInput `json:"AdminCreateUserConfig,omitempty"`
	UserPoolTags           map[string]string           `json:"UserPoolTags,omitempty"`
	DeletionProtection     string                      `json:"DeletionProtection,omitempty"`
}

// AdminCreateUserConfigInput represents the admin-create-user configuration in
// CreateUserPool / UpdateUserPool requests.
type AdminCreateUserConfigInput struct {
	AllowAdminCreateUserOnly bool `json:"AllowAdminCreateUserOnly,omitempty"`
}

// UpdateUserPoolRequest is the request for UpdateUserPool.
type UpdateUserPoolRequest struct {
	UserPoolSettings
	UserPoolID string `json:"UserPoolId"`
	PoolName   string `json:"PoolName,omitempty"`
}

// UpdateUserPoolResponse is the response for UpdateUserPool. AWS returns an
// empty document, so the struct has no fields.
type UpdateUserPoolResponse struct{}

// UserPoolPoliciesInput represents user pool policies in requests.
type UserPoolPoliciesInput struct {
	PasswordPolicy *PasswordPolicyInput `json:"PasswordPolicy,omitempty"`
}

// PasswordPolicyInput represents password policy in requests.
type PasswordPolicyInput struct {
	MinimumLength                 int32 `json:"MinimumLength,omitempty"`
	RequireUppercase              bool  `json:"RequireUppercase,omitempty"`
	RequireLowercase              bool  `json:"RequireLowercase,omitempty"`
	RequireNumbers                bool  `json:"RequireNumbers,omitempty"`
	RequireSymbols                bool  `json:"RequireSymbols,omitempty"`
	TemporaryPasswordValidityDays int32 `json:"TemporaryPasswordValidityDays,omitempty"`
}

// LambdaConfigInput represents Lambda config in requests.
type LambdaConfigInput struct {
	PreSignUp               string `json:"PreSignUp,omitempty"`
	CustomMessage           string `json:"CustomMessage,omitempty"`
	PostConfirmation        string `json:"PostConfirmation,omitempty"`
	PreAuthentication       string `json:"PreAuthentication,omitempty"`
	PostAuthentication      string `json:"PostAuthentication,omitempty"`
	DefineAuthChallenge     string `json:"DefineAuthChallenge,omitempty"`
	CreateAuthChallenge     string `json:"CreateAuthChallenge,omitempty"`
	VerifyAuthChallengeResp string `json:"VerifyAuthChallengeResponse,omitempty"`
	PreTokenGeneration      string `json:"PreTokenGeneration,omitempty"`
	UserMigration           string `json:"UserMigration,omitempty"`
}

// EmailConfigurationInput represents email configuration in requests.
type EmailConfigurationInput struct {
	SourceArn           string `json:"SourceArn,omitempty"`
	ReplyToEmailAddress string `json:"ReplyToEmailAddress,omitempty"`
	EmailSendingAccount string `json:"EmailSendingAccount,omitempty"`
}

// CreateUserPoolResponse is the response for CreateUserPool.
type CreateUserPoolResponse struct {
	UserPool *UserPoolOutput `json:"UserPool"`
}

// UserPoolOutput represents a user pool in API responses.
//
// Field set is sized to terraform-provider-aws's resourceUserPoolRead
// requirements: every nested struct it dereferences (Arn,
// AdminCreateUserConfig, AccountRecoverySetting, DeviceConfiguration,
// VerificationMessageTemplate, UserPoolAddOns, UsernameConfiguration,
// UserAttributeUpdateSettings) must be present (or explicitly nil) so the
// provider's flatten helpers don't nil-pointer-panic. SchemaAttributes,
// EstimatedNumberOfUsers, DeletionProtection, UserPoolTier, MfaConfiguration
// have sensible AWS-default values rather than zero values.
type UserPoolOutput struct {
	ID                          string                             `json:"Id"`
	Arn                         string                             `json:"Arn"`
	Name                        string                             `json:"Name"`
	Status                      string                             `json:"Status,omitempty"`
	CreationDate                float64                            `json:"CreationDate"`
	LastModifiedDate            float64                            `json:"LastModifiedDate"`
	Policies                    *UserPoolPoliciesOutput            `json:"Policies,omitempty"`
	LambdaConfig                *LambdaConfigOutput                `json:"LambdaConfig"`
	AutoVerifiedAttributes      []string                           `json:"AutoVerifiedAttributes"`
	UsernameAttributes          []string                           `json:"UsernameAttributes"`
	AliasAttributes             []string                           `json:"AliasAttributes"`
	MfaConfiguration            string                             `json:"MfaConfiguration"`
	EmailConfiguration          *EmailConfigurationOutput          `json:"EmailConfiguration,omitempty"`
	AdminCreateUserConfig       *AdminCreateUserConfigOutput       `json:"AdminCreateUserConfig"`
	AccountRecoverySetting      *AccountRecoverySettingOutput      `json:"AccountRecoverySetting"`
	DeviceConfiguration         *DeviceConfigurationOutput         `json:"DeviceConfiguration,omitempty"`
	VerificationMessageTemplate *VerificationMessageTemplateOutput `json:"VerificationMessageTemplate"`
	UserPoolAddOns              *UserPoolAddOnsOutput              `json:"UserPoolAddOns,omitempty"`
	UsernameConfiguration       *UsernameConfiguration             `json:"UsernameConfiguration,omitempty"`
	UserAttributeUpdateSettings *UserAttributeUpdateSettingsOutput `json:"UserAttributeUpdateSettings,omitempty"`
	SchemaAttributes            []SchemaAttributeOutput            `json:"SchemaAttributes"`
	UserPoolTags                map[string]string                  `json:"UserPoolTags"`
	EstimatedNumberOfUsers      int32                              `json:"EstimatedNumberOfUsers"`
	DeletionProtection          string                             `json:"DeletionProtection"`
	UserPoolTier                string                             `json:"UserPoolTier"`
	Domain                      string                             `json:"Domain,omitempty"`
	CustomDomain                string                             `json:"CustomDomain,omitempty"`
	SmsConfiguration            *SMSConfigurationOutput            `json:"SmsConfiguration,omitempty"`
	SmsAuthenticationMessage    string                             `json:"SmsAuthenticationMessage,omitempty"`
	EmailVerificationMessage    string                             `json:"EmailVerificationMessage,omitempty"`
	EmailVerificationSubject    string                             `json:"EmailVerificationSubject,omitempty"`
}

// AdminCreateUserConfigOutput mirrors AWS's AdminCreateUserConfigType.
type AdminCreateUserConfigOutput struct {
	AllowAdminCreateUserOnly  bool                   `json:"AllowAdminCreateUserOnly"`
	UnusedAccountValidityDays int32                  `json:"UnusedAccountValidityDays,omitempty"`
	InviteMessageTemplate     *MessageTemplateOutput `json:"InviteMessageTemplate,omitempty"`
}

// MessageTemplateOutput mirrors AWS's MessageTemplateType.
type MessageTemplateOutput struct {
	SMSMessage   string `json:"SMSMessage,omitempty"`
	EmailMessage string `json:"EmailMessage,omitempty"`
	EmailSubject string `json:"EmailSubject,omitempty"`
}

// AccountRecoverySettingOutput mirrors AWS's AccountRecoverySettingType.
type AccountRecoverySettingOutput struct {
	RecoveryMechanisms []RecoveryMechanismOutput `json:"RecoveryMechanisms"`
}

// RecoveryMechanismOutput is a single RecoveryOptionType entry.
type RecoveryMechanismOutput struct {
	Priority int32  `json:"Priority"`
	Name     string `json:"Name"`
}

// DeviceConfigurationOutput mirrors AWS's DeviceConfigurationType.
type DeviceConfigurationOutput struct {
	ChallengeRequiredOnNewDevice     bool `json:"ChallengeRequiredOnNewDevice"`
	DeviceOnlyRememberedOnUserPrompt bool `json:"DeviceOnlyRememberedOnUserPrompt"`
}

// VerificationMessageTemplateOutput mirrors AWS's VerificationMessageTemplateType.
type VerificationMessageTemplateOutput struct {
	SMSMessage         string `json:"SmsMessage,omitempty"`
	EmailMessage       string `json:"EmailMessage,omitempty"`
	EmailSubject       string `json:"EmailSubject,omitempty"`
	EmailMessageByLink string `json:"EmailMessageByLink,omitempty"`
	EmailSubjectByLink string `json:"EmailSubjectByLink,omitempty"`
	DefaultEmailOption string `json:"DefaultEmailOption,omitempty"`
}

// UserPoolAddOnsOutput mirrors AWS's UserPoolAddOnsType.
type UserPoolAddOnsOutput struct {
	AdvancedSecurityMode string `json:"AdvancedSecurityMode"`
}

// UserAttributeUpdateSettingsOutput mirrors AWS's UserAttributeUpdateSettingsType.
type UserAttributeUpdateSettingsOutput struct {
	AttributesRequireVerificationBeforeUpdate []string `json:"AttributesRequireVerificationBeforeUpdate"`
}

// SchemaAttributeOutput mirrors AWS's SchemaAttributeType (one entry per
// attribute in the user pool's schema).
type SchemaAttributeOutput struct {
	Name                       string                            `json:"Name"`
	AttributeDataType          string                            `json:"AttributeDataType"`
	DeveloperOnlyAttribute     bool                              `json:"DeveloperOnlyAttribute"`
	Mutable                    bool                              `json:"Mutable"`
	Required                   bool                              `json:"Required"`
	StringAttributeConstraints *StringAttributeConstraintsOutput `json:"StringAttributeConstraints,omitempty"`
	NumberAttributeConstraints *NumberAttributeConstraintsOutput `json:"NumberAttributeConstraints,omitempty"`
}

// StringAttributeConstraintsOutput mirrors AWS's StringAttributeConstraintsType.
type StringAttributeConstraintsOutput struct {
	MinLength string `json:"MinLength,omitempty"`
	MaxLength string `json:"MaxLength,omitempty"`
}

// NumberAttributeConstraintsOutput mirrors AWS's NumberAttributeConstraintsType.
type NumberAttributeConstraintsOutput struct {
	MinValue string `json:"MinValue,omitempty"`
	MaxValue string `json:"MaxValue,omitempty"`
}

// SMSConfigurationOutput mirrors AWS's SmsConfigurationType.
type SMSConfigurationOutput struct {
	SnsCallerArn string `json:"SnsCallerArn"`
	ExternalID   string `json:"ExternalId,omitempty"`
}

// UserPoolPoliciesOutput represents user pool policies in responses.
type UserPoolPoliciesOutput struct {
	PasswordPolicy *PasswordPolicyOutput `json:"PasswordPolicy,omitempty"`
}

// PasswordPolicyOutput represents password policy in responses.
type PasswordPolicyOutput struct {
	MinimumLength                 int32 `json:"MinimumLength"`
	RequireUppercase              bool  `json:"RequireUppercase"`
	RequireLowercase              bool  `json:"RequireLowercase"`
	RequireNumbers                bool  `json:"RequireNumbers"`
	RequireSymbols                bool  `json:"RequireSymbols"`
	TemporaryPasswordValidityDays int32 `json:"TemporaryPasswordValidityDays"`
}

// LambdaConfigOutput represents Lambda config in responses.
type LambdaConfigOutput struct {
	PreSignUp               string `json:"PreSignUp,omitempty"`
	CustomMessage           string `json:"CustomMessage,omitempty"`
	PostConfirmation        string `json:"PostConfirmation,omitempty"`
	PreAuthentication       string `json:"PreAuthentication,omitempty"`
	PostAuthentication      string `json:"PostAuthentication,omitempty"`
	DefineAuthChallenge     string `json:"DefineAuthChallenge,omitempty"`
	CreateAuthChallenge     string `json:"CreateAuthChallenge,omitempty"`
	VerifyAuthChallengeResp string `json:"VerifyAuthChallengeResponse,omitempty"`
	PreTokenGeneration      string `json:"PreTokenGeneration,omitempty"`
	UserMigration           string `json:"UserMigration,omitempty"`
}

// EmailConfigurationOutput represents email configuration in responses.
type EmailConfigurationOutput struct {
	SourceArn           string `json:"SourceArn,omitempty"`
	ReplyToEmailAddress string `json:"ReplyToEmailAddress,omitempty"`
	EmailSendingAccount string `json:"EmailSendingAccount,omitempty"`
}

// DescribeUserPoolRequest is the request for DescribeUserPool.
type DescribeUserPoolRequest struct {
	UserPoolID string `json:"UserPoolId"`
}

// DescribeUserPoolResponse is the response for DescribeUserPool.
type DescribeUserPoolResponse struct {
	UserPool *UserPoolOutput `json:"UserPool"`
}

// ListUserPoolsRequest is the request for ListUserPools.
type ListUserPoolsRequest struct {
	MaxResults *int32 `json:"MaxResults,omitempty"`
	NextToken  string `json:"NextToken,omitempty"`
}

// ListUserPoolsResponse is the response for ListUserPools.
type ListUserPoolsResponse struct {
	UserPools []UserPoolSummary `json:"UserPools"`
	NextToken string            `json:"NextToken,omitempty"`
}

// UserPoolSummary is a pool as ListUserPools gives it.
type UserPoolSummary struct {
	ID               string              `json:"Id"`
	Name             string              `json:"Name"`
	Status           string              `json:"Status,omitempty"`
	LambdaConfig     *LambdaConfigOutput `json:"LambdaConfig"`
	CreationDate     float64             `json:"CreationDate"`
	LastModifiedDate float64             `json:"LastModifiedDate"`
}

// DeleteUserPoolRequest is the request for DeleteUserPool.
type DeleteUserPoolRequest struct {
	UserPoolID string `json:"UserPoolId"`
}

// DeleteUserPoolResponse is the response for DeleteUserPool.
type DeleteUserPoolResponse struct{}

// CreateUserPoolClientRequest is the request for CreateUserPoolClient.
type CreateUserPoolClientRequest struct {
	UserPoolClientSettings
	UserPoolID     string `json:"UserPoolId"`
	ClientName     string `json:"ClientName"`
	GenerateSecret bool   `json:"GenerateSecret,omitempty"`
}

// UpdateUserPoolClientRequest is the request for UpdateUserPoolClient.
type UpdateUserPoolClientRequest struct {
	UserPoolClientSettings
	UserPoolID string `json:"UserPoolId"`
	ClientID   string `json:"ClientId"`
	ClientName string `json:"ClientName,omitempty"`
}

// UpdateUserPoolClientResponse is the response for UpdateUserPoolClient.
type UpdateUserPoolClientResponse struct {
	UserPoolClient *UserPoolClientOutput `json:"UserPoolClient"`
}

// UserPoolClientSettings are the settings that a request gives a client. One
// that it leaves out takes its default.
type UserPoolClientSettings struct {
	RefreshTokenValidity            int32               `json:"RefreshTokenValidity,omitempty"`
	AccessTokenValidity             int32               `json:"AccessTokenValidity,omitempty"`
	IDTokenValidity                 int32               `json:"IdTokenValidity,omitempty"`
	TokenValidityUnits              *TokenValidityUnits `json:"TokenValidityUnits,omitempty"`
	ExplicitAuthFlows               []string            `json:"ExplicitAuthFlows,omitempty"`
	SupportedIdentityProviders      []string            `json:"SupportedIdentityProviders,omitempty"`
	CallbackURLs                    []string            `json:"CallbackURLs,omitempty"`
	LogoutURLs                      []string            `json:"LogoutURLs,omitempty"`
	AllowedOAuthFlows               []string            `json:"AllowedOAuthFlows,omitempty"`
	AllowedOAuthScopes              []string            `json:"AllowedOAuthScopes,omitempty"`
	AllowedOAuthFlowsUserPoolClient bool                `json:"AllowedOAuthFlowsUserPoolClient,omitempty"`
	DefaultRedirectURI              string              `json:"DefaultRedirectURI,omitempty"`
	PreventUserExistenceErrors      string              `json:"PreventUserExistenceErrors,omitempty"`
	EnableTokenRevocation           *bool               `json:"EnableTokenRevocation,omitempty"`
	AuthSessionValidity             int32               `json:"AuthSessionValidity,omitempty"`
	ReadAttributes                  []string            `json:"ReadAttributes,omitempty"`
	WriteAttributes                 []string            `json:"WriteAttributes,omitempty"`
}

// CreateUserPoolClientResponse is the response for CreateUserPoolClient.
type CreateUserPoolClientResponse struct {
	UserPoolClient *UserPoolClientOutput `json:"UserPoolClient"`
}

// UserPoolClientOutput represents a user pool client in API responses.
type UserPoolClientOutput struct {
	ClientID                        string              `json:"ClientId"`
	ClientName                      string              `json:"ClientName"`
	UserPoolID                      string              `json:"UserPoolId"`
	ClientSecret                    string              `json:"ClientSecret,omitempty"`
	CreationDate                    float64             `json:"CreationDate"`
	LastModifiedDate                float64             `json:"LastModifiedDate"`
	RefreshTokenValidity            int32               `json:"RefreshTokenValidity"`
	AccessTokenValidity             int32               `json:"AccessTokenValidity,omitempty"`
	IDTokenValidity                 int32               `json:"IdTokenValidity,omitempty"`
	TokenValidityUnits              *TokenValidityUnits `json:"TokenValidityUnits"`
	ExplicitAuthFlows               []string            `json:"ExplicitAuthFlows,omitempty"`
	SupportedIdentityProviders      []string            `json:"SupportedIdentityProviders,omitempty"`
	CallbackURLs                    []string            `json:"CallbackURLs,omitempty"`
	LogoutURLs                      []string            `json:"LogoutURLs,omitempty"`
	AllowedOAuthFlows               []string            `json:"AllowedOAuthFlows,omitempty"`
	AllowedOAuthScopes              []string            `json:"AllowedOAuthScopes,omitempty"`
	AllowedOAuthFlowsUserPoolClient bool                `json:"AllowedOAuthFlowsUserPoolClient"`
	DefaultRedirectURI              string              `json:"DefaultRedirectURI,omitempty"`
	PreventUserExistenceErrors      string              `json:"PreventUserExistenceErrors,omitempty"`
	EnableTokenRevocation           bool                `json:"EnableTokenRevocation"`
	AuthSessionValidity             int32               `json:"AuthSessionValidity"`
	ReadAttributes                  []string            `json:"ReadAttributes,omitempty"`
	WriteAttributes                 []string            `json:"WriteAttributes,omitempty"`
}

// DescribeUserPoolClientRequest is the request for DescribeUserPoolClient.
type DescribeUserPoolClientRequest struct {
	UserPoolID string `json:"UserPoolId"`
	ClientID   string `json:"ClientId"`
}

// DescribeUserPoolClientResponse is the response for DescribeUserPoolClient.
type DescribeUserPoolClientResponse struct {
	UserPoolClient *UserPoolClientOutput `json:"UserPoolClient"`
}

// ListUserPoolClientsRequest is the request for ListUserPoolClients.
type ListUserPoolClientsRequest struct {
	UserPoolID string `json:"UserPoolId"`
	MaxResults *int32 `json:"MaxResults,omitempty"`
	NextToken  string `json:"NextToken,omitempty"`
}

// ListUserPoolClientsResponse is the response for ListUserPoolClients.
type ListUserPoolClientsResponse struct {
	UserPoolClients []UserPoolClientSummary `json:"UserPoolClients"`
	NextToken       string                  `json:"NextToken,omitempty"`
}

// UserPoolClientSummary is a client as ListUserPoolClients gives it, which
// says nothing of its secret.
type UserPoolClientSummary struct {
	ClientID   string `json:"ClientId"`
	ClientName string `json:"ClientName"`
	UserPoolID string `json:"UserPoolId"`
}

// DeleteUserPoolClientRequest is the request for DeleteUserPoolClient.
type DeleteUserPoolClientRequest struct {
	UserPoolID string `json:"UserPoolId"`
	ClientID   string `json:"ClientId"`
}

// DeleteUserPoolClientResponse is the response for DeleteUserPoolClient.
type DeleteUserPoolClientResponse struct{}

// AdminCreateUserRequest is the request for AdminCreateUser.
type AdminCreateUserRequest struct {
	UserPoolID             string               `json:"UserPoolId"`
	Username               string               `json:"Username"`
	UserAttributes         []UserAttributeInput `json:"UserAttributes,omitempty"`
	TemporaryPassword      string               `json:"TemporaryPassword,omitempty"`
	ForceAliasCreation     bool                 `json:"ForceAliasCreation,omitempty"`
	MessageAction          string               `json:"MessageAction,omitempty"`
	DesiredDeliveryMediums []string             `json:"DesiredDeliveryMediums,omitempty"`
}

// UserAttributeInput represents a user attribute in requests.
type UserAttributeInput struct {
	Name  string `json:"Name"`
	Value string `json:"Value"`
}

// AdminUpdateUserAttributesRequest is the request for AdminUpdateUserAttributes.
type AdminUpdateUserAttributesRequest struct {
	UserPoolID     string               `json:"UserPoolId"`
	Username       string               `json:"Username"`
	UserAttributes []UserAttributeInput `json:"UserAttributes"`
}

// AdminDeleteUserAttributesRequest is the request for AdminDeleteUserAttributes.
type AdminDeleteUserAttributesRequest struct {
	UserPoolID         string   `json:"UserPoolId"`
	Username           string   `json:"Username"`
	UserAttributeNames []string `json:"UserAttributeNames"`
}

// UpdateUserAttributesRequest is the request for UpdateUserAttributes.
type UpdateUserAttributesRequest struct {
	AccessToken    string               `json:"AccessToken"`
	UserAttributes []UserAttributeInput `json:"UserAttributes"`
}

// DeleteUserAttributesRequest is the request for DeleteUserAttributes.
type DeleteUserAttributesRequest struct {
	AccessToken        string   `json:"AccessToken"`
	UserAttributeNames []string `json:"UserAttributeNames"`
}

// accessTokenClaims are the claims of an access token that say whose it is.
type accessTokenClaims struct {
	Sub      string `json:"sub"`
	Issuer   string `json:"iss"`
	TokenUse string `json:"token_use"`
	Username string `json:"username"`
	Expires  int64  `json:"exp"`
	EventID  string `json:"event_id"`
}

// AdminCreateUserResponse is the response for AdminCreateUser.
type AdminCreateUserResponse struct {
	User *UserOutput `json:"User"`
}

// UserOutput represents a user in API responses.
type UserOutput struct {
	Username             string                `json:"Username"`
	Attributes           []UserAttributeOutput `json:"Attributes,omitempty"`
	UserCreateDate       float64               `json:"UserCreateDate"`
	UserLastModifiedDate float64               `json:"UserLastModifiedDate"`
	Enabled              bool                  `json:"Enabled"`
	UserStatus           string                `json:"UserStatus"`
	MFAOptions           []MFAOptionOutput     `json:"MFAOptions,omitempty"`
}

// UserAttributeOutput represents a user attribute in responses.
type UserAttributeOutput struct {
	Name  string `json:"Name"`
	Value string `json:"Value"`
}

// MFAOptionOutput represents an MFA option in responses.
type MFAOptionOutput struct {
	DeliveryMedium string `json:"DeliveryMedium"`
	AttributeName  string `json:"AttributeName"`
}

// AdminGetUserRequest is the request for AdminGetUser.
type AdminGetUserRequest struct {
	UserPoolID string `json:"UserPoolId"`
	Username   string `json:"Username"`
}

// AdminGetUserResponse is the response for AdminGetUser.
type AdminGetUserResponse struct {
	Username             string                `json:"Username"`
	UserAttributes       []UserAttributeOutput `json:"UserAttributes,omitempty"`
	UserCreateDate       float64               `json:"UserCreateDate"`
	UserLastModifiedDate float64               `json:"UserLastModifiedDate"`
	Enabled              bool                  `json:"Enabled"`
	UserStatus           string                `json:"UserStatus"`
	MFAOptions           []MFAOptionOutput     `json:"MFAOptions,omitempty"`
}

// GetUserRequest is the request for GetUser.
type GetUserRequest struct {
	AccessToken string `json:"AccessToken"`
}

// GetUserResponse is the response for GetUser.
type GetUserResponse struct {
	Username       string                `json:"Username"`
	UserAttributes []UserAttributeOutput `json:"UserAttributes"`
}

// ChangePasswordRequest is the request for ChangePassword.
type ChangePasswordRequest struct {
	AccessToken      string `json:"AccessToken"`
	PreviousPassword string `json:"PreviousPassword"`
	ProposedPassword string `json:"ProposedPassword"`
}

// GlobalSignOutRequest is the request for GlobalSignOut.
type GlobalSignOutRequest struct {
	AccessToken string `json:"AccessToken"`
}

// AdminResetUserPasswordRequest is the request for AdminResetUserPassword.
type AdminResetUserPasswordRequest struct {
	UserPoolID    string `json:"UserPoolId"`
	Username      string `json:"Username"`
	MessageAction string `json:"MessageAction,omitempty"`
}

// GetUserAttributeVerificationCodeRequest is the request for
// GetUserAttributeVerificationCode.
type GetUserAttributeVerificationCodeRequest struct {
	AccessToken   string `json:"AccessToken"`
	AttributeName string `json:"AttributeName"`
}

// VerifyUserAttributeRequest is the request for VerifyUserAttribute.
type VerifyUserAttributeRequest struct {
	AccessToken   string `json:"AccessToken"`
	AttributeName string `json:"AttributeName"`
	Code          string `json:"Code"`
}

// UpdateUserAttributesResponse is the response for UpdateUserAttributes.
type UpdateUserAttributesResponse struct {
	CodeDeliveryDetailsList []CodeDeliveryDetails `json:"CodeDeliveryDetailsList,omitempty"`
}

// DeleteUserRequest is the request for DeleteUser.
type DeleteUserRequest struct {
	AccessToken string `json:"AccessToken"`
}

// AddCustomAttributesRequest is the request for AddCustomAttributes. Its
// attributes are given as those of CreateUserPool are.
type AddCustomAttributesRequest struct {
	UserPoolID       string                  `json:"UserPoolId"`
	CustomAttributes []SchemaAttributeOutput `json:"CustomAttributes"`
}

// TagResourceRequest is the request for TagResource.
type TagResourceRequest struct {
	ResourceArn string            `json:"ResourceArn"`
	Tags        map[string]string `json:"Tags"`
}

// UntagResourceRequest is the request for UntagResource.
type UntagResourceRequest struct {
	ResourceArn string   `json:"ResourceArn"`
	TagKeys     []string `json:"TagKeys"`
}

// ListTagsForResourceRequest is the request for ListTagsForResource.
type ListTagsForResourceRequest struct {
	ResourceArn string `json:"ResourceArn"`
}

// ListTagsForResourceResponse is the response for ListTagsForResource.
type ListTagsForResourceResponse struct {
	Tags map[string]string `json:"Tags"`
}

// RevokeTokenRequest is the request for RevokeToken.
type RevokeTokenRequest struct {
	ClientID     string `json:"ClientId"`
	ClientSecret string `json:"ClientSecret,omitempty"`
	Token        string `json:"Token"`
}

// AdminUserRequest is the request of an administrator's operation that takes
// only the user it is about.
type AdminUserRequest struct {
	UserPoolID string `json:"UserPoolId"`
	Username   string `json:"Username"`
}

// Group is a group of users of a pool, which their tokens name.
type Group struct {
	GroupName   string
	UserPoolID  string
	Description string
	RoleArn     string
	// Precedence orders the roles of groups, of which 0 is the highest, and is
	// nil for a group that has none.
	Precedence       *int32
	CreationDate     time.Time
	LastModifiedDate time.Time
}

// GroupRequest is the request of the operations on one group. What it leaves out
// of an update stays as it is.
type GroupRequest struct {
	UserPoolID  string  `json:"UserPoolId"`
	GroupName   string  `json:"GroupName"`
	Description *string `json:"Description,omitempty"`
	RoleArn     *string `json:"RoleArn,omitempty"`
	Precedence  *int32  `json:"Precedence,omitempty"`
}

// GroupOutput is a group in a response.
type GroupOutput struct {
	GroupName        string  `json:"GroupName"`
	UserPoolID       string  `json:"UserPoolId"`
	Description      string  `json:"Description,omitempty"`
	RoleArn          string  `json:"RoleArn,omitempty"`
	Precedence       *int32  `json:"Precedence,omitempty"`
	CreationDate     float64 `json:"CreationDate"`
	LastModifiedDate float64 `json:"LastModifiedDate"`
}

// GroupResponse is the response about one group.
type GroupResponse struct {
	Group *GroupOutput `json:"Group"`
}

// ListGroupsRequest is the request for ListGroups.
type ListGroupsRequest struct {
	UserPoolID string `json:"UserPoolId"`
	Limit      *int32 `json:"Limit,omitempty"`
	NextToken  string `json:"NextToken,omitempty"`
}

// ListGroupsResponse is a page of groups.
type ListGroupsResponse struct {
	Groups    []*GroupOutput `json:"Groups"`
	NextToken string         `json:"NextToken,omitempty"`
}

// GroupMembershipRequest names a user and the group that they join or leave.
type GroupMembershipRequest struct {
	UserPoolID string `json:"UserPoolId"`
	Username   string `json:"Username"`
	GroupName  string `json:"GroupName"`
}

// AdminListGroupsForUserRequest is the request for AdminListGroupsForUser.
type AdminListGroupsForUserRequest struct {
	UserPoolID string `json:"UserPoolId"`
	Username   string `json:"Username"`
	Limit      *int32 `json:"Limit,omitempty"`
	NextToken  string `json:"NextToken,omitempty"`
}

// ListUsersInGroupRequest is the request for ListUsersInGroup.
type ListUsersInGroupRequest struct {
	UserPoolID string `json:"UserPoolId"`
	GroupName  string `json:"GroupName"`
	Limit      *int32 `json:"Limit,omitempty"`
	NextToken  string `json:"NextToken,omitempty"`
}

// ListUsersInGroupResponse is a page of the members of a group.
type ListUsersInGroupResponse struct {
	Users     []*UserOutput `json:"Users"`
	NextToken string        `json:"NextToken,omitempty"`
}

// UserPoolDomainRequest is the request of the operations on a domain.
type UserPoolDomainRequest struct {
	Domain              string              `json:"Domain"`
	UserPoolID          string              `json:"UserPoolId,omitempty"`
	CustomDomainConfig  *CustomDomainConfig `json:"CustomDomainConfig,omitempty"`
	ManagedLoginVersion *int32              `json:"ManagedLoginVersion,omitempty"`
}

// CustomDomainConfig holds the certificate of a custom domain.
type CustomDomainConfig struct {
	CertificateArn string `json:"CertificateArn"`
}

// UserPoolDomainResponse is the response of creating or updating a domain.
type UserPoolDomainResponse struct {
	CloudFrontDomain    string `json:"CloudFrontDomain,omitempty"`
	ManagedLoginVersion *int32 `json:"ManagedLoginVersion,omitempty"`
}

// DescribeUserPoolDomainResponse is the response for DescribeUserPoolDomain.
type DescribeUserPoolDomainResponse struct {
	DomainDescription *DomainDescription `json:"DomainDescription"`
}

// DomainDescription describes a domain, and is empty for one that no pool has.
type DomainDescription struct {
	UserPoolID             string              `json:"UserPoolId,omitempty"`
	AWSAccountID           string              `json:"AWSAccountId,omitempty"`
	Domain                 string              `json:"Domain,omitempty"`
	CloudFrontDistribution string              `json:"CloudFrontDistribution,omitempty"`
	Status                 string              `json:"Status,omitempty"`
	CustomDomainConfig     *CustomDomainConfig `json:"CustomDomainConfig,omitempty"`
	ManagedLoginVersion    *int32              `json:"ManagedLoginVersion,omitempty"`
}

// AdminDeleteUserRequest is the request for AdminDeleteUser.
type AdminDeleteUserRequest struct {
	UserPoolID string `json:"UserPoolId"`
	Username   string `json:"Username"`
}

// AdminDeleteUserResponse is the response for AdminDeleteUser.
type AdminDeleteUserResponse struct{}

// AdminSetUserPasswordRequest is the request for AdminSetUserPassword.
type AdminSetUserPasswordRequest struct {
	UserPoolID string `json:"UserPoolId"`
	Username   string `json:"Username"`
	Password   string `json:"Password"`
	Permanent  bool   `json:"Permanent"`
}

// AdminSetUserPasswordResponse is the response for AdminSetUserPassword.
type AdminSetUserPasswordResponse struct{}

// ListUsersRequest is the request for ListUsers.
type ListUsersRequest struct {
	UserPoolID      string   `json:"UserPoolId"`
	AttributesToGet []string `json:"AttributesToGet,omitempty"`
	Limit           *int32   `json:"Limit,omitempty"`
	PaginationToken string   `json:"PaginationToken,omitempty"`
	Filter          string   `json:"Filter,omitempty"`
}

// ListUsersResponse is the response for ListUsers.
type ListUsersResponse struct {
	Users           []UserOutput `json:"Users"`
	PaginationToken string       `json:"PaginationToken,omitempty"`
}

// SignUpRequest is the request for SignUp.
type SignUpRequest struct {
	ClientID       string               `json:"ClientId"`
	Username       string               `json:"Username"`
	Password       string               `json:"Password"`
	UserAttributes []UserAttributeInput `json:"UserAttributes,omitempty"`
	SecretHash     string               `json:"SecretHash,omitempty"`
}

// SignUpResponse is the response for SignUp.
type SignUpResponse struct {
	UserConfirmed bool   `json:"UserConfirmed"`
	UserSub       string `json:"UserSub"`
	// CodeDeliveryDetails says where the code to confirm with went, and is
	// left out when none was sent.
	CodeDeliveryDetails *CodeDeliveryDetails `json:"CodeDeliveryDetails,omitempty"`
}

// ConfirmSignUpRequest is the request for ConfirmSignUp.
type ConfirmSignUpRequest struct {
	ClientID         string `json:"ClientId"`
	Username         string `json:"Username"`
	ConfirmationCode string `json:"ConfirmationCode"`
	SecretHash       string `json:"SecretHash,omitempty"`
	// ForceAliasCreation takes an alias that another user has.
	ForceAliasCreation bool `json:"ForceAliasCreation,omitempty"`
}

// ConfirmSignUpResponse is the response for ConfirmSignUp.
type ConfirmSignUpResponse struct{}

// ForgotPasswordRequest is the request for ForgotPassword.
type ForgotPasswordRequest struct {
	ClientID   string `json:"ClientId"`
	Username   string `json:"Username"`
	SecretHash string `json:"SecretHash,omitempty"`
}

// ConfirmForgotPasswordRequest is the request for ConfirmForgotPassword.
type ConfirmForgotPasswordRequest struct {
	ClientID         string `json:"ClientId"`
	Username         string `json:"Username"`
	ConfirmationCode string `json:"ConfirmationCode"`
	Password         string `json:"Password"`
	SecretHash       string `json:"SecretHash,omitempty"`
}

// ResendConfirmationCodeRequest is the request for ResendConfirmationCode.
type ResendConfirmationCodeRequest struct {
	ClientID   string `json:"ClientId"`
	Username   string `json:"Username"`
	SecretHash string `json:"SecretHash,omitempty"`
}

// CodeDeliveryResponse is the response of an operation that sends a code.
type CodeDeliveryResponse struct {
	CodeDeliveryDetails *CodeDeliveryDetails `json:"CodeDeliveryDetails"`
}

// CodeDeliveryDetails says where a code has gone.
type CodeDeliveryDetails struct {
	AttributeName  string `json:"AttributeName"`
	DeliveryMedium string `json:"DeliveryMedium"`
	Destination    string `json:"Destination"`
}

// InitiateAuthRequest is the request for InitiateAuth.
type InitiateAuthRequest struct {
	AuthFlow       string            `json:"AuthFlow"`
	ClientID       string            `json:"ClientId"`
	AuthParameters map[string]string `json:"AuthParameters,omitempty"`
}

// InitiateAuthResponse is the response for InitiateAuth, and for the other
// requests that sign a user in, whose shape is the same.
type InitiateAuthResponse struct {
	ChallengeName        string                `json:"ChallengeName,omitempty"`
	Session              string                `json:"Session,omitempty"`
	ChallengeParameters  map[string]string     `json:"ChallengeParameters,omitempty"`
	AuthenticationResult *AuthenticationResult `json:"AuthenticationResult,omitempty"`
}

// AdminInitiateAuthRequest is the request for AdminInitiateAuth.
type AdminInitiateAuthRequest struct {
	UserPoolID     string            `json:"UserPoolId"`
	ClientID       string            `json:"ClientId"`
	AuthFlow       string            `json:"AuthFlow"`
	AuthParameters map[string]string `json:"AuthParameters,omitempty"`
}

// GetTokensFromRefreshTokenRequest is the request for
// GetTokensFromRefreshToken.
type GetTokensFromRefreshTokenRequest struct {
	ClientID     string `json:"ClientId"`
	ClientSecret string `json:"ClientSecret,omitempty"`
	RefreshToken string `json:"RefreshToken"`
}

// AuthenticationResult represents authentication result.
type AuthenticationResult struct {
	AccessToken  string `json:"AccessToken"`
	ExpiresIn    int32  `json:"ExpiresIn"`
	TokenType    string `json:"TokenType"`
	RefreshToken string `json:"RefreshToken,omitempty"`
	IDToken      string `json:"IdToken"`
}

// RespondToAuthChallengeRequest is the request for RespondToAuthChallenge.
type RespondToAuthChallengeRequest struct {
	ChallengeName      string            `json:"ChallengeName"`
	ClientID           string            `json:"ClientId"`
	ChallengeResponses map[string]string `json:"ChallengeResponses,omitempty"`
	Session            string            `json:"Session,omitempty"`
}

// AdminRespondToAuthChallengeRequest is the request for
// AdminRespondToAuthChallenge.
type AdminRespondToAuthChallengeRequest struct {
	UserPoolID         string            `json:"UserPoolId"`
	ChallengeName      string            `json:"ChallengeName"`
	ClientID           string            `json:"ClientId"`
	ChallengeResponses map[string]string `json:"ChallengeResponses,omitempty"`
	Session            string            `json:"Session,omitempty"`
}

// ErrorResponse represents a Cognito error response.
type ErrorResponse struct {
	Type    string `json:"__type"`
	Message string `json:"message"`
}

// ServiceError represents a Cognito service error.
type ServiceError = service.CodedError

// MfaConfig represents the stored MFA configuration for a user pool.
type MfaConfig struct {
	MfaConfiguration              string                         `json:"MfaConfiguration"`
	SmsMfaConfiguration           *SmsMfaConfiguration           `json:"SmsMfaConfiguration,omitempty"`
	SoftwareTokenMfaConfiguration *SoftwareTokenMfaConfiguration `json:"SoftwareTokenMfaConfiguration,omitempty"`
}

// SmsMfaConfiguration represents SMS MFA configuration.
type SmsMfaConfiguration struct {
	SmsAuthenticationMessage string                        `json:"SmsAuthenticationMessage,omitempty"`
	SmsConfiguration         *SmsMfaConfigSmsConfiguration `json:"SmsConfiguration,omitempty"`
}

// SmsMfaConfigSmsConfiguration represents the SMS configuration within SMS MFA.
type SmsMfaConfigSmsConfiguration struct {
	SnsCallerArn string `json:"SnsCallerArn,omitempty"`
	ExternalID   string `json:"ExternalId,omitempty"`
}

// SoftwareTokenMfaConfiguration represents software token MFA configuration.
type SoftwareTokenMfaConfiguration struct {
	Enabled bool `json:"Enabled"`
}

// GetUserPoolMfaConfigRequest is the request for GetUserPoolMfaConfig.
type GetUserPoolMfaConfigRequest struct {
	UserPoolID string `json:"UserPoolId"`
}

// GetUserPoolMfaConfigResponse is the response for GetUserPoolMfaConfig.
type GetUserPoolMfaConfigResponse struct {
	MfaConfiguration              string                               `json:"MfaConfiguration"`
	SmsMfaConfiguration           *SmsMfaConfigurationOutput           `json:"SmsMfaConfiguration,omitempty"`
	SoftwareTokenMfaConfiguration *SoftwareTokenMfaConfigurationOutput `json:"SoftwareTokenMfaConfiguration,omitempty"`
}

// SmsMfaConfigurationOutput represents SMS MFA configuration in responses.
type SmsMfaConfigurationOutput struct {
	SmsAuthenticationMessage string                        `json:"SmsAuthenticationMessage,omitempty"`
	SmsConfiguration         *SmsMfaConfigSmsConfiguration `json:"SmsConfiguration,omitempty"`
}

// SoftwareTokenMfaConfigurationOutput represents software token MFA configuration in responses.
type SoftwareTokenMfaConfigurationOutput struct {
	Enabled bool `json:"Enabled"`
}

// SetUserPoolMfaConfigRequest is the request for SetUserPoolMfaConfig.
type SetUserPoolMfaConfigRequest struct {
	UserPoolID                    string                              `json:"UserPoolId"`
	MfaConfiguration              string                              `json:"MfaConfiguration"`
	SmsMfaConfiguration           *SmsMfaConfigurationInput           `json:"SmsMfaConfiguration,omitempty"`
	SoftwareTokenMfaConfiguration *SoftwareTokenMfaConfigurationInput `json:"SoftwareTokenMfaConfiguration,omitempty"`
}

// SmsMfaConfigurationInput represents SMS MFA configuration in requests.
type SmsMfaConfigurationInput struct {
	SmsAuthenticationMessage string                        `json:"SmsAuthenticationMessage,omitempty"`
	SmsConfiguration         *SmsMfaConfigSmsConfiguration `json:"SmsConfiguration,omitempty"`
}

// SoftwareTokenMfaConfigurationInput represents software token MFA configuration in requests.
type SoftwareTokenMfaConfigurationInput struct {
	Enabled bool `json:"Enabled"`
}

// SetUserPoolMfaConfigResponse is the response for SetUserPoolMfaConfig.
type SetUserPoolMfaConfigResponse struct {
	MfaConfiguration              string                               `json:"MfaConfiguration"`
	SmsMfaConfiguration           *SmsMfaConfigurationOutput           `json:"SmsMfaConfiguration,omitempty"`
	SoftwareTokenMfaConfiguration *SoftwareTokenMfaConfigurationOutput `json:"SoftwareTokenMfaConfiguration,omitempty"`
}
