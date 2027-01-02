package route53resolver

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
)

const (
	errLimitExceeded = "LimitExceededException"

	statusAttached = "ATTACHED"
)

// newAddress returns an address attached to an endpoint.
func newAddress(subnetID, ip, ipv6, now string) *IPAddressResponse {
	return &IPAddressResponse{
		IPAddressID:      "rslvr-ip-" + uuid.New().String()[:8],
		SubnetID:         subnetID,
		IP:               ip,
		IPv6:             ipv6,
		Status:           statusAttached,
		CreationTime:     now,
		ModificationTime: now,
	}
}

// checkAddressRequest checks the endpoint and the address that an address
// operation names.
func checkAddressRequest(endpointID string, address *IPAddressUpdate) error {
	if err := checkLength("ResolverEndpointId", endpointID, 1, maxIDLength); err != nil {
		return err
	}

	if address == nil {
		return invalidParameter("IpAddress is required")
	}

	return nil
}

// checkAssociateAddress checks the values of an
// AssociateResolverEndpointIpAddress request.
func checkAssociateAddress(req *AssociateResolverEndpointIPAddressRequest) error {
	if err := checkAddressRequest(req.ResolverEndpointID, req.IPAddress); err != nil {
		return err
	}

	if a := req.IPAddress; a.SubnetID == "" && a.IP == "" && a.IPv6 == "" {
		return invalidParameter("SubnetId or Ip is required")
	}

	return nil
}

// checkDisassociateAddress checks the values of a
// DisassociateResolverEndpointIpAddress request.
func checkDisassociateAddress(req *DisassociateResolverEndpointIPAddressRequest) error {
	if err := checkAddressRequest(req.ResolverEndpointID, req.IPAddress); err != nil {
		return err
	}

	if *req.IPAddress == (IPAddressUpdate{}) {
		return invalidParameter("IpId, SubnetId or Ip is required")
	}

	return nil
}

// names reports whether the address has every value that update names.
func (a *IPAddressResponse) names(update *IPAddressUpdate) bool {
	matches := func(wanted, value string) bool { return wanted == "" || wanted == value }

	return matches(update.IPAddressID, a.IPAddressID) && matches(update.SubnetID, a.SubnetID) &&
		matches(update.IP, a.IP) && matches(update.IPv6, a.IPv6)
}

// freeIPv4 returns an IPv4 address the endpoint does not have yet, which stands
// for the one Resolver chooses from the subnet.
func (e *ResolverEndpoint) freeIPv4() string {
	for n := 0; ; n++ {
		ip := fmt.Sprintf("10.0.%d.%d", n, n+1)
		if !slices.ContainsFunc(e.IPAddresses, func(a *IPAddressResponse) bool { return a.IP == ip }) {
			return ip
		}
	}
}

// checkNewAddress checks that the endpoint can take the address.
func (e *ResolverEndpoint) checkNewAddress(update *IPAddressUpdate) error {
	if len(e.IPAddresses) >= maxIPAddresses {
		return &ResolverError{
			Code:    errLimitExceeded,
			Message: fmt.Sprintf("An endpoint has at most %d IP addresses", maxIPAddresses),
		}
	}

	taken := func(a *IPAddressResponse) bool {
		return (update.IP != "" && a.IP == update.IP) || (update.IPv6 != "" && a.IPv6 == update.IPv6)
	}
	if slices.ContainsFunc(e.IPAddresses, taken) {
		return &ResolverError{Code: errResourceExists, Message: "The endpoint already has the IP address"}
	}

	return nil
}

// AssociateResolverEndpointIPAddress adds an address to an endpoint, choosing
// the ones the request leaves out.
func (s *MemoryStorage) AssociateResolverEndpointIPAddress(
	_ context.Context, endpointID string, update *IPAddressUpdate,
) (*ResolverEndpoint, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	endpoint, err := s.endpointLocked(endpointID)
	if err != nil {
		return nil, err
	}

	if err := endpoint.checkNewAddress(update); err != nil {
		return nil, err
	}

	now := time.Now().UTC().Format(time.RFC3339)
	address := newAddress(update.SubnetID, update.IP, update.IPv6, now)

	if address.IP == "" && endpoint.ResolverEndpointType != endpointTypeIPv6 {
		address.IP = endpoint.freeIPv4()
	}

	if address.IPv6 == "" && endpoint.ResolverEndpointType != endpointTypeIPv4 {
		address.IPv6 = endpoint.freeIPv6()
	}

	endpoint.IPAddresses = append(endpoint.IPAddresses, address)
	endpoint.IPAddressCount = len(endpoint.IPAddresses)
	endpoint.ModificationTime = now

	s.saveLocked()

	return endpoint.clone(), nil
}

// DisassociateResolverEndpointIPAddress removes the one address that the request
// names from an endpoint. An endpoint keeps at least two.
func (s *MemoryStorage) DisassociateResolverEndpointIPAddress(
	_ context.Context, endpointID string, update *IPAddressUpdate,
) (*ResolverEndpoint, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	endpoint, err := s.endpointLocked(endpointID)
	if err != nil {
		return nil, err
	}

	named := func(a *IPAddressResponse) bool { return a.names(update) }

	first := slices.IndexFunc(endpoint.IPAddresses, named)
	if first < 0 {
		return nil, &ResolverError{Code: errResourceNotFound, Message: "The endpoint does not have the IP address"}
	}

	if slices.ContainsFunc(endpoint.IPAddresses[first+1:], named) {
		return nil, &ResolverError{Code: errInvalidRequest, Message: "The request names more than one IP address"}
	}

	if len(endpoint.IPAddresses) <= minIPAddresses {
		return nil, &ResolverError{
			Code:    errInvalidRequest,
			Message: fmt.Sprintf("An endpoint has at least %d IP addresses", minIPAddresses),
		}
	}

	endpoint.IPAddresses = slices.Delete(endpoint.IPAddresses, first, first+1)
	endpoint.IPAddressCount = len(endpoint.IPAddresses)
	endpoint.ModificationTime = time.Now().UTC().Format(time.RFC3339)

	s.saveLocked()

	return endpoint.clone(), nil
}
