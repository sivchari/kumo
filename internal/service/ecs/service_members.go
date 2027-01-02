package ecs

import (
	"encoding/json"
	"maps"
	"slices"
)

// keptServiceMembers are the members of a service that kumo has no use for and
// reports as they were given. Other members of a request that it does not know
// are dropped, as some are not those of a service.
var keptServiceMembers = []string{
	"availabilityZoneRebalancing",
	"enableECSManagedTags",
	"enableExecuteCommand",
	"placementConstraints",
	"placementStrategy",
	"serviceRegistries",
}

// decodeServiceRequest decodes the request data into fields, a pointer to a
// struct that embeds settings.
func decodeServiceRequest(data []byte, fields any, settings *ServiceSettings) error {
	members, err := splitMembers(data, fields)
	if err != nil {
		return err
	}

	maps.DeleteFunc(members, func(name string, _ json.RawMessage) bool {
		return !slices.Contains(keptServiceMembers, name)
	})

	settings.Members = members

	return nil
}

// MarshalJSON encodes the service with its kept members.
func (s *ServiceResource) MarshalJSON() ([]byte, error) {
	type fields ServiceResource

	return joinMembers((*fields)(s), s.Members)
}

// UnmarshalJSON decodes a persisted service, which keeps every member that was
// saved.
func (s *ServiceResource) UnmarshalJSON(data []byte) error {
	type fields ServiceResource

	members, err := splitMembers(data, (*fields)(s))
	if err != nil {
		return err
	}

	s.Members = members

	return nil
}

// UnmarshalJSON decodes a CreateService request.
func (r *CreateServiceRequest) UnmarshalJSON(data []byte) error {
	type fields CreateServiceRequest

	return decodeServiceRequest(data, (*fields)(r), &r.ServiceSettings)
}

// UnmarshalJSON decodes an UpdateService request.
func (r *UpdateServiceRequest) UnmarshalJSON(data []byte) error {
	type fields UpdateServiceRequest

	return decodeServiceRequest(data, (*fields)(r), &r.ServiceSettings)
}
