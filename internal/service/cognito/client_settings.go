package cognito

import "cmp"

// defaultAuthSessionMinutes is the AuthSessionValidity of a client that gives
// none.
const defaultAuthSessionMinutes = 3

// configure replaces the settings of the client with those of a request, and
// refuses token validity that Cognito does not take.
func (c *UserPoolClient) configure(settings *UserPoolClientSettings) error {
	c.RefreshTokenValidity = settings.RefreshTokenValidity
	c.AccessTokenValidity = settings.AccessTokenValidity
	c.IDTokenValidity = settings.IDTokenValidity
	c.TokenValidityUnits = cmp.Or(settings.TokenValidityUnits, &TokenValidityUnits{})
	c.ExplicitAuthFlows = settings.ExplicitAuthFlows
	c.SupportedIdentityProviders = settings.SupportedIdentityProviders
	c.CallbackURLs = settings.CallbackURLs
	c.LogoutURLs = settings.LogoutURLs
	c.AllowedOAuthFlows = settings.AllowedOAuthFlows
	c.AllowedOAuthScopes = settings.AllowedOAuthScopes
	c.AllowedOAuthFlowsUserPoolClient = settings.AllowedOAuthFlowsUserPoolClient
	c.DefaultRedirectURI = settings.DefaultRedirectURI
	c.PreventUserExistenceErrors = settings.PreventUserExistenceErrors
	c.EnableTokenRevocation = settings.EnableTokenRevocation
	c.AuthSessionValidity = settings.AuthSessionValidity
	c.ReadAttributes = settings.ReadAttributes
	c.WriteAttributes = settings.WriteAttributes

	if err := c.checkTokenValidity(); err != nil {
		return err
	}

	if c.RefreshTokenValidity == 0 {
		unit := timeUnit(c.units().RefreshToken, day)
		c.RefreshTokenValidity = int32(defaultRefreshLifetime.Seconds() / unit.Seconds())
	}

	return nil
}

// revokesTokens reports whether the tokens of the client can be revoked, which
// they can unless it says otherwise.
func (c *UserPoolClient) revokesTokens() bool {
	return c.EnableTokenRevocation == nil || *c.EnableTokenRevocation
}
