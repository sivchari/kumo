package apigatewayv2

import (
	"maps"
	"slices"
)

// The storage hands out copies, so that a caller can read them without the lock
// while later requests change the stored values. Each clone returns nil for nil.

func (a *API) clone() *API {
	if a == nil {
		return nil
	}

	out := *a
	out.Tags = maps.Clone(a.Tags)
	out.CorsConfiguration = a.CorsConfiguration.clone()

	return &out
}

func (c *Cors) clone() *Cors {
	if c == nil {
		return nil
	}

	out := *c
	out.AllowOrigins = slices.Clone(c.AllowOrigins)
	out.AllowMethods = slices.Clone(c.AllowMethods)
	out.AllowHeaders = slices.Clone(c.AllowHeaders)
	out.ExposeHeaders = slices.Clone(c.ExposeHeaders)

	return &out
}

func (r *Route) clone() *Route {
	if r == nil {
		return nil
	}

	out := *r
	out.AuthorizationScopes = slices.Clone(r.AuthorizationScopes)
	out.RequestModels = maps.Clone(r.RequestModels)
	out.RequestParameters = maps.Clone(r.RequestParameters)

	return &out
}

func (i *Integration) clone() *Integration {
	if i == nil {
		return nil
	}

	out := *i
	out.RequestParameters = maps.Clone(i.RequestParameters)
	out.RequestTemplates = maps.Clone(i.RequestTemplates)

	if i.ResponseParameters != nil {
		out.ResponseParameters = make(map[string]map[string]string, len(i.ResponseParameters))
		for status, parameters := range i.ResponseParameters {
			out.ResponseParameters[status] = maps.Clone(parameters)
		}
	}

	if i.TLSConfig != nil {
		config := *i.TLSConfig
		out.TLSConfig = &config
	}

	return &out
}

func (s *Stage) clone() *Stage {
	if s == nil {
		return nil
	}

	out := *s
	out.RouteSettings = maps.Clone(s.RouteSettings)
	out.StageVariables = maps.Clone(s.StageVariables)
	out.Tags = maps.Clone(s.Tags)

	if s.DefaultRouteSettings != nil {
		settings := *s.DefaultRouteSettings
		out.DefaultRouteSettings = &settings
	}

	if s.AccessLogSettings != nil {
		settings := *s.AccessLogSettings
		out.AccessLogSettings = &settings
	}

	return &out
}

func (a *Authorizer) clone() *Authorizer {
	if a == nil {
		return nil
	}

	out := *a
	out.IdentitySource = slices.Clone(a.IdentitySource)

	if a.JWTConfiguration != nil {
		config := *a.JWTConfiguration
		config.Audience = slices.Clone(config.Audience)
		out.JWTConfiguration = &config
	}

	return &out
}

func (d *Deployment) clone() *Deployment {
	if d == nil {
		return nil
	}

	out := *d
	out.Routes = cloneEntries(d.Routes, (*Route).clone)
	out.Integrations = cloneEntries(d.Integrations, (*Integration).clone)

	return &out
}

// cloneEntries copies entries by ID, leaving out the null ones a snapshot may
// hold.
func cloneEntries[T any](entries map[string]*T, clone func(*T) *T) map[string]*T {
	if entries == nil {
		return nil
	}

	out := make(map[string]*T, len(entries))

	for id, entry := range entries {
		if entry != nil {
			out[id] = clone(entry)
		}
	}

	return out
}
