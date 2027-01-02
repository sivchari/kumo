package ecs

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"slices"
)

const (
	settingContainerInsights = "containerInsights"

	valueEnabled  = "enabled"
	valueDisabled = "disabled"
	valueEnhanced = "enhanced"

	includeSettings       = "SETTINGS"
	includeConfigurations = "CONFIGURATIONS"

	capacityFargate     = "FARGATE"
	capacityFargateSpot = "FARGATE_SPOT"
)

// ClusterSetting is a setting of a cluster.
type ClusterSetting struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// UpdateClusterRequest represents an UpdateCluster or UpdateClusterSettings
// request.
type UpdateClusterRequest struct {
	Cluster                string           `json:"cluster"`
	Settings               []ClusterSetting `json:"settings,omitempty"`
	Configuration          json.RawMessage  `json:"configuration,omitempty"`
	ServiceConnectDefaults json.RawMessage  `json:"serviceConnectDefaults,omitempty"`
}

// PutClusterCapacityProvidersRequest represents a PutClusterCapacityProviders
// request.
type PutClusterCapacityProvidersRequest struct {
	Cluster                         string          `json:"cluster"`
	CapacityProviders               []string        `json:"capacityProviders"`
	DefaultCapacityProviderStrategy json.RawMessage `json:"defaultCapacityProviderStrategy"`
}

// UpdateClusterResponse represents the response of the actions that change a
// cluster.
type UpdateClusterResponse struct {
	Cluster *Cluster `json:"cluster"`
}

// checkClusterSettings fails if a cluster cannot have the settings.
func checkClusterSettings(settings []ClusterSetting) error {
	for _, setting := range settings {
		if setting.Name != settingContainerInsights ||
			!slices.Contains([]string{valueEnabled, valueDisabled, valueEnhanced}, setting.Value) {
			return &Error{Code: errInvalidParameter, Message: "Invalid cluster setting: " + setting.Name + "=" + setting.Value}
		}
	}

	return nil
}

// checkCapacityProviders fails if a cluster cannot use the providers, or the
// strategy names one that is not among them. kumo has only those of Fargate, as
// it has no action that creates another.
func checkCapacityProviders(providers []string, strategy json.RawMessage) error {
	for _, provider := range providers {
		if provider != capacityFargate && provider != capacityFargateSpot {
			return &Error{Code: errInvalidParameter, Message: "The specified capacity provider does not exist: " + provider}
		}
	}

	for _, item := range strategyItems(strategy) {
		if !slices.Contains(providers, item.CapacityProvider) {
			return &Error{
				Code:    errInvalidParameter,
				Message: "The capacity provider strategy names a provider that the cluster does not have: " + item.CapacityProvider,
			}
		}
	}

	return nil
}

// mergeSettings returns the settings with those given in place of the same
// names.
func mergeSettings(settings, given []ClusterSetting) []ClusterSetting {
	out := slices.Clone(settings)

	for _, setting := range given {
		if i := slices.IndexFunc(out, func(s ClusterSetting) bool { return s.Name == setting.Name }); i >= 0 {
			out[i] = setting
		} else {
			out = append(out, setting)
		}
	}

	return out
}

// applyDefaults fills what ECS reports for every cluster, insights being the
// containerInsights of the account.
func (c *Cluster) applyDefaults(insights string) {
	c.Settings = mergeSettings([]ClusterSetting{{Name: settingContainerInsights, Value: insights}}, c.Settings)
	c.applyCapacityDefaults()
}

// applyCapacityDefaults reports no capacity providers as empty lists.
func (c *Cluster) applyCapacityDefaults() {
	if c.CapacityProviders == nil {
		c.CapacityProviders = []string{}
	}

	if c.DefaultCapacityProviderStrategy == nil {
		c.DefaultCapacityProviderStrategy = json.RawMessage("[]")
	}
}

// onlyIncluded leaves out what a description was not asked for.
func (c *Cluster) onlyIncluded(include []string) {
	if !slices.Contains(include, includeTags) {
		c.Tags = nil
	}

	if !slices.Contains(include, includeSettings) {
		c.Settings = nil
	}

	if !slices.Contains(include, includeConfigurations) {
		c.Configuration = nil
	}
}

// UpdateCluster handles the UpdateCluster and UpdateClusterSettings actions.
func (s *Service) UpdateCluster(w http.ResponseWriter, r *http.Request) {
	var req UpdateClusterRequest
	if !readRequest(w, r, &req) {
		return
	}

	if err := checkClusterSettings(req.Settings); err != nil {
		handleECSError(w, err)

		return
	}

	s.editCluster(w, r, req.Cluster, func(cluster *Cluster) {
		cluster.Settings = mergeSettings(cluster.Settings, req.Settings)

		if req.Configuration != nil {
			cluster.Configuration = req.Configuration
		}

		if req.ServiceConnectDefaults != nil {
			cluster.ServiceConnectDefaults = req.ServiceConnectDefaults
		}
	})
}

// PutClusterCapacityProviders handles the PutClusterCapacityProviders action.
func (s *Service) PutClusterCapacityProviders(w http.ResponseWriter, r *http.Request) {
	var req PutClusterCapacityProvidersRequest
	if !readRequest(w, r, &req) {
		return
	}

	if err := checkCapacityProviders(req.CapacityProviders, req.DefaultCapacityProviderStrategy); err != nil {
		handleECSError(w, err)

		return
	}

	s.editCluster(w, r, req.Cluster, func(cluster *Cluster) {
		cluster.CapacityProviders = req.CapacityProviders
		cluster.DefaultCapacityProviderStrategy = req.DefaultCapacityProviderStrategy
		cluster.applyCapacityDefaults()
	})
}

// editCluster changes a cluster and answers with it.
func (s *Service) editCluster(w http.ResponseWriter, r *http.Request, ref string, edit func(*Cluster)) {
	cluster, err := s.storage.EditCluster(r.Context(), ref, edit)
	if err != nil {
		handleECSError(w, err)

		return
	}

	writeJSONResponse(w, UpdateClusterResponse{Cluster: cluster})
}

// EditCluster changes the cluster of the name or ARN and returns it. edit must
// replace the slices it changes, which responses share.
func (m *MemoryStorage) EditCluster(_ context.Context, ref string, edit func(*Cluster)) (*Cluster, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	cluster, ok := m.Clusters[m.resolveClusterArn(cmp.Or(ref, defaultClusterName))]
	if !ok {
		return nil, &Error{Code: errClusterNotFound, Message: msgClusterNotFound}
	}

	edit(cluster)
	m.saveLocked()

	out := *cluster

	return &out, nil
}
