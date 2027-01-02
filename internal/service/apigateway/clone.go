package apigateway

import (
	"maps"
	"slices"
)

// The storage hands out copies, so that a caller can read them without the lock
// while later requests change the stored values. Each clone returns nil for nil.

func (a *RestAPI) clone() *RestAPI {
	if a == nil {
		return nil
	}

	out := *a
	out.Tags = maps.Clone(a.Tags)

	if a.EndpointConfiguration != nil {
		config := *a.EndpointConfiguration
		config.Types = slices.Clone(config.Types)
		config.VpcEndpointIDs = slices.Clone(config.VpcEndpointIDs)
		out.EndpointConfiguration = &config
	}

	return &out
}

func (r *Resource) clone() *Resource {
	if r == nil {
		return nil
	}

	out := *r
	out.ResourceMethods = make(map[string]Method, len(r.ResourceMethods))

	for verb := range r.ResourceMethods {
		method := r.ResourceMethods[verb]
		out.ResourceMethods[verb] = method.clone()
	}

	return &out
}

func (m *Method) clone() Method {
	out := *m
	out.MethodIntegration = m.MethodIntegration.clone()
	out.AuthorizationScopes = slices.Clone(m.AuthorizationScopes)
	out.RequestParameters = maps.Clone(m.RequestParameters)
	out.RequestModels = maps.Clone(m.RequestModels)
	out.MethodResponses = cloneEntries(m.MethodResponses, func(r *MethodResponse) {
		r.ResponseParameters = maps.Clone(r.ResponseParameters)
		r.ResponseModels = maps.Clone(r.ResponseModels)
	})

	return out
}

// cloneEntries copies a map of pointers, cloneInside copying what each entry
// refers to. The null entries a snapshot may hold are left out.
func cloneEntries[V any](entries map[string]*V, cloneInside func(*V)) map[string]*V {
	if entries == nil {
		return nil
	}

	out := make(map[string]*V, len(entries))

	for key, entry := range entries {
		if entry != nil {
			copied := *entry
			cloneInside(&copied)
			out[key] = &copied
		}
	}

	return out
}

func (i *Integration) clone() *Integration {
	if i == nil {
		return nil
	}

	out := *i
	out.CacheKeyParameters = slices.Clone(i.CacheKeyParameters)
	out.RequestParameters = maps.Clone(i.RequestParameters)
	out.RequestTemplates = maps.Clone(i.RequestTemplates)
	out.IntegrationResponses = cloneEntries(i.IntegrationResponses, func(r *IntegrationResponse) {
		r.ResponseParameters = maps.Clone(r.ResponseParameters)
		r.ResponseTemplates = maps.Clone(r.ResponseTemplates)
	})

	return &out
}

func (d *Deployment) clone() *Deployment {
	if d == nil {
		return nil
	}

	out := *d
	out.Resources = cloneResources(d.Resources)
	out.Authorizers = cloneAuthorizers(d.Authorizers)

	return &out
}

func cloneAuthorizers(authorizers map[string]*Authorizer) map[string]*Authorizer {
	return cloneEntries(authorizers, func(a *Authorizer) { a.ProviderARNs = slices.Clone(a.ProviderARNs) })
}

// cloneResources copies resources by ID, leaving out the null entries a
// snapshot may hold.
func cloneResources(resources map[string]*Resource) map[string]*Resource {
	if resources == nil {
		return nil
	}

	out := make(map[string]*Resource, len(resources))

	for id, resource := range resources {
		if resource != nil {
			out[id] = resource.clone()
		}
	}

	return out
}

func (s *Stage) clone() *Stage {
	if s == nil {
		return nil
	}

	out := *s
	out.Tags = maps.Clone(s.Tags)
	out.Variables = maps.Clone(s.Variables)

	if s.AccessLogSettings != nil {
		settings := *s.AccessLogSettings
		out.AccessLogSettings = &settings
	}

	out.MethodSettings = cloneEntries(s.MethodSettings, func(*MethodSetting) {})

	return &out
}

func (a *Authorizer) clone() *Authorizer {
	if a == nil {
		return nil
	}

	out := *a
	out.ProviderARNs = slices.Clone(a.ProviderARNs)

	return &out
}
