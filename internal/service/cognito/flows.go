package cognito

import (
	"slices"
	"strings"
)

// The values of ExplicitAuthFlows. Those without the ALLOW_ prefix are the
// older ones, which a client cannot mix with the others.
const (
	allowPrefix            = "ALLOW_"
	allowUserPassword      = "ALLOW_USER_PASSWORD_AUTH"
	allowAdminUserPassword = "ALLOW_ADMIN_USER_PASSWORD_AUTH"
	allowUserSRP           = "ALLOW_USER_SRP_AUTH"
	allowRefreshToken      = "ALLOW_REFRESH_TOKEN_AUTH"
	legacyUserPassword     = string(AuthFlowUserPasswordAuth)
	legacyAdminNoSRP       = string(AuthFlowAdminNoSRPAuth)
	legacyCustomAuthOnly   = "CUSTOM_AUTH_FLOW_ONLY"
)

// allows reports whether the client lets a user sign in with the flow. A client
// that names no ALLOW_ value takes refresh tokens and SRP.
func (c *UserPoolClient) allows(flow AuthFlowType) bool {
	has := func(value string) bool { return slices.Contains(c.ExplicitAuthFlows, value) }
	older := !slices.ContainsFunc(c.ExplicitAuthFlows, func(value string) bool {
		return strings.HasPrefix(value, allowPrefix)
	})

	switch flow {
	case AuthFlowRefreshTokenAuth, AuthFlowRefreshToken:
		return older || has(allowRefreshToken)
	case AuthFlowUserSRPAuth:
		return older && !has(legacyCustomAuthOnly) || has(allowUserSRP)
	case AuthFlowUserPasswordAuth:
		return has(allowUserPassword) || has(legacyUserPassword)
	case AuthFlowAdminUserPasswordAuth, AuthFlowAdminNoSRPAuth:
		return has(allowAdminUserPassword) || has(legacyAdminNoSRP)
	case AuthFlowCustomAuth:
		return false
	default:
		return false
	}
}

// flowParameters returns the parameters that a sign-in with the flow needs.
func flowParameters(flow AuthFlowType) []string {
	switch flow {
	case AuthFlowRefreshTokenAuth, AuthFlowRefreshToken:
		return []string{paramRefreshToken}
	case AuthFlowUserSRPAuth:
		return []string{paramUsername, paramSRPA}
	case AuthFlowUserPasswordAuth, AuthFlowAdminUserPasswordAuth, AuthFlowAdminNoSRPAuth:
		return []string{paramUsername, paramPassword}
	case AuthFlowCustomAuth:
		return nil
	default:
		return nil
	}
}

// require refuses a sign-in that lacks one of the parameters.
func (req authRequest) require(names ...string) error {
	for _, name := range names {
		if req.parameters[name] == "" {
			return invalidParameter("Missing required parameter " + name)
		}
	}

	return nil
}

// supported reports whether the operation that got req takes its flow. Only
// AdminInitiateAuth takes the password of an administrator's sign-in, and only
// InitiateAuth that of a user's own.
func (req authRequest) supported() bool {
	switch req.flow {
	case AuthFlowRefreshTokenAuth, AuthFlowRefreshToken, AuthFlowUserSRPAuth:
		return true
	case AuthFlowUserPasswordAuth:
		return !req.admin
	case AuthFlowAdminUserPasswordAuth, AuthFlowAdminNoSRPAuth:
		return req.admin
	case AuthFlowCustomAuth:
		return false
	default:
		return false
	}
}
