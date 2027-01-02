package cognito

import "time"

// The units of token validity.
const (
	unitSeconds = "seconds"
	unitMinutes = "minutes"
	unitHours   = "hours"
	unitDays    = "days"
)

const day = 24 * time.Hour

// The lifetimes of the tokens of a client that says nothing about them.
const (
	defaultTokenLifetime   = time.Hour
	defaultRefreshLifetime = 30 * day
)

// The lifetimes that Cognito lets a client choose.
const (
	minTokenLifetime   = 5 * time.Minute
	maxTokenLifetime   = day
	minRefreshLifetime = time.Hour
	maxRefreshLifetime = 3650 * day
)

// timeUnit returns the length of the unit, or def when unit is empty. It returns
// 0 for a unit that Cognito does not know.
func timeUnit(unit string, def time.Duration) time.Duration {
	switch unit {
	case "":
		return def
	case unitSeconds:
		return time.Second
	case unitMinutes:
		return time.Minute
	case unitHours:
		return time.Hour
	case unitDays:
		return day
	default:
		return 0
	}
}

// units returns the units that the client gave, which are empty where it gave
// none.
func (c *UserPoolClient) units() TokenValidityUnits {
	if c.TokenValidityUnits == nil {
		return TokenValidityUnits{}
	}

	return *c.TokenValidityUnits
}

// lifetime returns how long validity units of length unit last, or def when
// validity is 0.
func lifetime(validity int32, unit, def time.Duration) time.Duration {
	if validity == 0 {
		return def
	}

	return time.Duration(validity) * unit
}

// accessTokenLifetime returns how long an access token of the client lives.
func (c *UserPoolClient) accessTokenLifetime() time.Duration {
	return lifetime(c.AccessTokenValidity, timeUnit(c.units().AccessToken, time.Hour), defaultTokenLifetime)
}

// idTokenLifetime returns how long an ID token of the client lives.
func (c *UserPoolClient) idTokenLifetime() time.Duration {
	return lifetime(c.IDTokenValidity, timeUnit(c.units().IDToken, time.Hour), defaultTokenLifetime)
}

// refreshTokenLifetime returns how long a refresh token of the client lives.
func (c *UserPoolClient) refreshTokenLifetime() time.Duration {
	return lifetime(c.RefreshTokenValidity, timeUnit(c.units().RefreshToken, day), defaultRefreshLifetime)
}

// checkTokenValidity refuses units and lifetimes that Cognito does not take.
func (c *UserPoolClient) checkTokenValidity() error {
	units := c.units()
	for _, unit := range []string{units.AccessToken, units.IDToken, units.RefreshToken} {
		if timeUnit(unit, time.Second) == 0 {
			return invalidParameter("Invalid time unit: " + unit)
		}
	}

	for _, d := range []time.Duration{c.accessTokenLifetime(), c.idTokenLifetime()} {
		if d < minTokenLifetime || d > maxTokenLifetime {
			return invalidParameter("Access and ID token validity must be between 5 minutes and 1 day")
		}
	}

	if d := c.refreshTokenLifetime(); d < minRefreshLifetime || d > maxRefreshLifetime {
		return invalidParameter("Refresh token validity must be between 1 hour and 10 years")
	}

	return nil
}

// adoptEarlierTokenValidity gives a client saved by an earlier version, which
// kept no units and took the access and ID token validity as minutes, the units
// that keep its tokens living as long.
func (c *UserPoolClient) adoptEarlierTokenValidity() {
	if c.TokenValidityUnits == nil {
		c.TokenValidityUnits = &TokenValidityUnits{AccessToken: unitMinutes, IDToken: unitMinutes}
	}
}

// invalidParameter returns the error of a request that has an invalid
// parameter.
func invalidParameter(message string) error {
	return &ServiceError{Code: errInvalidParameter, Message: message}
}
