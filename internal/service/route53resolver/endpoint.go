package route53resolver

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"
)

// maxUpdatedAddresses is the documented limit of UpdateIpAddresses.
const maxUpdatedAddresses = 50

// turnedOn reports whether a request turns a setting on.
func turnedOn(setting *bool) bool {
	return setting != nil && *setting
}

// checkEndpointSettings refuses a setting turned on for an endpoint of a
// direction that does not have it.
func checkEndpointSettings(direction string, settings *EndpointSettings) error {
	outbound := direction == directionOutbound

	switch {
	case outbound && turnedOn(settings.DNS64Enabled):
		return &ResolverError{Code: errInvalidRequest, Message: "Dns64Enabled is for inbound endpoints only"}
	case !outbound && turnedOn(settings.Ipv6InternetAccessEnabled):
		return &ResolverError{Code: errInvalidRequest, Message: "Ipv6InternetAccessEnabled is for outbound endpoints only"}
	case !outbound && turnedOn(settings.TargetNameServerMetricsEnabled):
		return &ResolverError{Code: errInvalidRequest, Message: "TargetNameServerMetricsEnabled is for outbound endpoints only"}
	}

	return nil
}

// apply changes the settings that a request names.
func (e *ResolverEndpoint) apply(settings *EndpointSettings) {
	for _, setting := range []struct {
		requested *bool
		kept      *bool
	}{
		{settings.DNS64Enabled, &e.DNS64Enabled},
		{settings.Ipv6InternetAccessEnabled, &e.Ipv6InternetAccessEnabled},
		{settings.RniEnhancedMetricsEnabled, &e.RniEnhancedMetricsEnabled},
		{settings.TargetNameServerMetricsEnabled, &e.TargetNameServerMetricsEnabled},
	} {
		if setting.requested != nil {
			*setting.kept = *setting.requested
		}
	}
}

// checkEndpointUpdateRequest checks the values of an UpdateResolverEndpoint
// request that do not depend on the endpoint.
func checkEndpointUpdateRequest(req *UpdateResolverEndpointRequest) error {
	if err := checkLength("ResolverEndpointId", req.ResolverEndpointID, 1, maxIDLength); err != nil {
		return err
	}

	if req.Name != nil {
		if err := checkName(*req.Name); err != nil {
			return err
		}
	}

	if req.Protocols != nil && len(req.Protocols) == 0 {
		return invalidParameter("Protocols must have at least 1 item")
	}

	if req.ResolverEndpointType != "" {
		if err := checkOneOf("ResolverEndpointType", req.ResolverEndpointType, endpointTypes); err != nil {
			return err
		}
	}

	if len(req.UpdateIPAddresses) > maxUpdatedAddresses {
		return invalidParameter("UpdateIpAddresses must have at most %d items", maxUpdatedAddresses)
	}

	if slices.ContainsFunc(req.UpdateIPAddresses, func(a UpdateIPAddress) bool { return a.IPAddressID == "" || a.IPv6 == "" }) {
		return invalidParameter("IpId and Ipv6 are required")
	}

	return nil
}

// checkProtocolChange checks the new Protocols of an endpoint. An inbound
// endpoint keeps Do53 until it also has the protocol that replaces it.
func checkProtocolChange(endpoint *ResolverEndpoint, requested []string) error {
	if requested == nil {
		return nil
	}

	if err := checkProtocols(endpoint.Direction, requested); err != nil {
		return err
	}

	onlyDo53 := slices.Equal(endpoint.Protocols, []string{protocolDo53})
	if endpoint.Direction == directionInbound && onlyDo53 && !slices.Contains(requested, protocolDo53) {
		return &ResolverError{Code: errInvalidRequest, Message: "Add the new protocol next to Do53 before removing Do53"}
	}

	return nil
}

// checkEndpointUpdate checks an UpdateResolverEndpoint request against the
// endpoint it changes.
func checkEndpointUpdate(endpoint *ResolverEndpoint, req *UpdateResolverEndpointRequest) error {
	if err := checkProtocolChange(endpoint, req.Protocols); err != nil {
		return err
	}

	endpointType := endpoint.ResolverEndpointType
	if req.ResolverEndpointType != "" && req.ResolverEndpointType != endpointType {
		// IPV4 and DUALSTACK are the types an endpoint can change between.
		if endpointType == endpointTypeIPv6 || req.ResolverEndpointType == endpointTypeIPv6 {
			return &ResolverError{Code: errInvalidRequest, Message: "Changing from or to IPV6 is not supported"}
		}

		endpointType = req.ResolverEndpointType
	}

	if len(req.UpdateIPAddresses) > 0 && endpointType != endpointTypeDualStack {
		return &ResolverError{Code: errInvalidRequest, Message: "UpdateIpAddresses is for DUALSTACK endpoints"}
	}

	for _, update := range req.UpdateIPAddresses {
		if endpoint.address(update.IPAddressID) == nil {
			return &ResolverError{
				Code:    errResourceNotFound,
				Message: fmt.Sprintf("IP address with ID '%s' does not exist", update.IPAddressID),
			}
		}
	}

	return checkEndpointSettings(endpoint.Direction, &req.EndpointSettings)
}

// address returns the address of the endpoint with the ID, or nil.
func (e *ResolverEndpoint) address(id string) *IPAddressResponse {
	i := slices.IndexFunc(e.IPAddresses, func(a *IPAddressResponse) bool { return a.IPAddressID == id })
	if i < 0 {
		return nil
	}

	return e.IPAddresses[i]
}

// freeIPv6 returns an IPv6 address the endpoint does not have yet, which stands
// for the one Resolver chooses from the subnet.
func (e *ResolverEndpoint) freeIPv6() string {
	for n := 1; ; n++ {
		ip := fmt.Sprintf("2001:db8::%x", n)
		if !slices.ContainsFunc(e.IPAddresses, func(a *IPAddressResponse) bool { return a.IPv6 == ip }) {
			return ip
		}
	}
}

// changeType gives the addresses of the endpoint what its new type needs.
func (e *ResolverEndpoint) changeType(endpointType string, updates []UpdateIPAddress) {
	e.ResolverEndpointType = endpointType

	for _, update := range updates {
		e.address(update.IPAddressID).IPv6 = update.IPv6
	}

	for _, address := range e.IPAddresses {
		switch {
		case endpointType == endpointTypeIPv4:
			address.IPv6 = ""
		case address.IPv6 == "":
			address.IPv6 = e.freeIPv6()
		}
	}
}

// endpointLocked returns the stored endpoint with the ID.
func (s *MemoryStorage) endpointLocked(id string) (*ResolverEndpoint, error) {
	endpoint, exists := s.Endpoints[id]
	if !exists {
		return nil, &ResolverError{
			Code:    errResourceNotFound,
			Message: fmt.Sprintf("Resolver endpoint with ID '%s' does not exist", id),
		}
	}

	return endpoint, nil
}

// UpdateResolverEndpoint changes the settings of an endpoint that the request
// names. A refused request changes nothing.
func (s *MemoryStorage) UpdateResolverEndpoint(
	_ context.Context, req *UpdateResolverEndpointRequest,
) (*ResolverEndpoint, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	endpoint, err := s.endpointLocked(req.ResolverEndpointID)
	if err != nil {
		return nil, err
	}

	if err := checkEndpointUpdate(endpoint, req); err != nil {
		return nil, err
	}

	if req.Name != nil {
		endpoint.Name = *req.Name
	}

	if req.Protocols != nil {
		endpoint.Protocols = slices.Clone(req.Protocols)
	}

	// An update that names no type keeps it, and may still set IPv6 addresses.
	if req.ResolverEndpointType != "" || len(req.UpdateIPAddresses) > 0 {
		endpoint.changeType(cmp.Or(req.ResolverEndpointType, endpoint.ResolverEndpointType), req.UpdateIPAddresses)
	}

	endpoint.apply(&req.EndpointSettings)
	endpoint.ModificationTime = time.Now().UTC().Format(time.RFC3339)

	s.saveLocked()

	return endpoint.clone(), nil
}
