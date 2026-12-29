package ec2

import (
	"context"
	"encoding/xml"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
)

// NAT gateway constants.
const (
	natGatewayStateDeleted           = "deleted"
	natGatewayAddressStatusSucceeded = "succeeded"
	interfaceTypeNatGateway          = "nat_gateway"
	connectivityTypePrivate          = "private"

	errCodeInvalidNatGatewayIDNotFound = "InvalidNatGatewayID.NotFound"
)

// addNatInterfaceLocked gives the gateway a network interface that holds the
// address in the subnet, and puts its Elastic IP address on that interface.
// The caller must hold the lock.
func (m *MemoryStorage) addNatInterfaceLocked(natgw *NatGateway, subnet *Subnet, interfaceID, address string) {
	eni := &NetworkInterface{
		NetworkInterfaceID: interfaceID,
		SubnetID:           subnet.SubnetID,
		VpcID:              subnet.VpcID,
		AvailabilityZone:   subnet.AvailabilityZone,
		Description:        "Interface for NAT Gateway " + natgw.NatGatewayID,
		OwnerID:            service.AccountID(),
		Status:             networkInterfaceStatusInUse,
		MacAddress:         newMacAddress(),
		PrivateIPAddress:   address,
		InterfaceType:      interfaceTypeNatGateway,
		NatGatewayID:       natgw.NatGatewayID,
	}

	m.NetworkInterfaces[interfaceID] = eni
	subnet.AvailableIPAddressCount--
	natgw.NetworkInterfaceID, natgw.PrivateIPAddress = interfaceID, address

	// An address that something else took over since stays where it is.
	addr, ok := m.Addresses[natgw.AllocationID]
	if ok && addr.InstanceID == "" && addr.NetworkInterfaceID == "" {
		addr.NetworkInterfaceID, addr.NetworkInterfaceOwnerID = interfaceID, eni.OwnerID
		addr.PrivateIPAddress = address
	}
}

// ensureNatInterfacesLocked gives each NAT gateway from a snapshot of an
// earlier version its network interface, if its subnet has a free address. The
// caller must hold the lock.
func (m *MemoryStorage) ensureNatInterfacesLocked() {
	for _, id := range slices.Sorted(maps.Keys(m.NatGateways)) {
		natgw := m.NatGateways[id]

		subnet, ok := m.Subnets[natgw.SubnetID]
		if !ok || natgw.State == natGatewayStateDeleted || natgw.NetworkInterfaceID != "" {
			continue
		}

		address, err := m.subnetIPLocked(subnet, "")
		if err != nil {
			continue
		}

		// Derived, so that loading the same snapshot names the same interface.
		m.addNatInterfaceLocked(natgw, subnet, derivedID(networkInterfaceIDPrefix, id), address)
	}
}

// natGatewayViewLocked returns a copy of the gateway with what its Elastic IP
// address says of it. The caller must hold the lock.
func (m *MemoryStorage) natGatewayViewLocked(natgw *NatGateway) *NatGateway {
	out := natgw.clone()

	if addr, ok := m.Addresses[out.AllocationID]; ok {
		out.PublicIP = addr.PublicIP

		if out.NetworkInterfaceID != "" && addr.NetworkInterfaceID == out.NetworkInterfaceID {
			out.AssociationID = addr.AssociationID
		}
	}

	return out
}

// claimNatAddressLocked binds the Elastic IP address a public NAT gateway is
// created with, so that it cannot be released or reused while the gateway
// holds it. A gateway created without an allocation ID has no address. The
// caller must hold the lock.
func (m *MemoryStorage) claimNatAddressLocked(allocationID string) error {
	if allocationID == "" {
		return nil
	}

	addr, ok := m.Addresses[allocationID]
	if !ok {
		return addressAllocationNotFound(allocationID)
	}

	if addr.AssociationID != "" {
		return &Error{
			Code:    errCodeResourceAlreadyAssociated,
			Message: fmt.Sprintf("Elastic IP address %s is already associated", allocationID),
		}
	}

	addr.AssociationID = newResourceID(associationIDPrefix)

	return nil
}

// DeleteNatGateway deletes a NAT gateway and its network interface. The gateway
// stays visible in the deleted state, as AWS keeps it for about an hour, and the
// Elastic IP address it held is disassociated but not released. Deleting a
// gateway that is already deleted succeeds and changes nothing.
func (m *MemoryStorage) DeleteNatGateway(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	natgw, ok := m.NatGateways[id]
	if !ok {
		return &Error{
			Code:    errCodeInvalidNatGatewayIDNotFound,
			Message: fmt.Sprintf("The natGateway ID '%s' does not exist", id),
		}
	}

	if natgw.State == natGatewayStateDeleted {
		return nil
	}

	natgw.State = natGatewayStateDeleted
	natgw.DeleteTime = time.Now()

	if eni, ok := m.NetworkInterfaces[natgw.NetworkInterfaceID]; ok {
		m.removeNetworkInterfaceLocked(eni)
	}

	// The address is the gateway's own only while nothing else holds it.
	if addr, ok := m.Addresses[natgw.AllocationID]; ok && addr.InstanceID == "" && addr.NetworkInterfaceID == "" {
		m.detachAddressLocked(addr)
	}

	m.saveLocked()

	return nil
}

// XMLDeleteNatGatewayResponse is the XML response for DeleteNatGateway.
type XMLDeleteNatGatewayResponse struct {
	XMLName      xml.Name `xml:"DeleteNatGatewayResponse"`
	Xmlns        string   `xml:"xmlns,attr"`
	RequestID    string   `xml:"requestId"`
	NatGatewayID string   `xml:"natGatewayId"`
}

// DeleteNatGateway handles the DeleteNatGateway action.
func (s *Service) DeleteNatGateway(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	id := r.Form.Get("NatGatewayId")
	if !requireEC2Parameter(w, id == "", "NatGatewayId") {
		return
	}

	if err := s.storage.DeleteNatGateway(r.Context(), id); err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, XMLDeleteNatGatewayResponse{Xmlns: ec2XMLNS, RequestID: uuid.New().String(), NatGatewayID: id})
}

// CreateNatGateway creates a new NAT gateway.
func (m *MemoryStorage) CreateNatGateway(_ context.Context, req *CreateNatGatewayRequest) (*NatGateway, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	subnet, exists := m.Subnets[req.SubnetID]
	if !exists {
		return nil, &Error{
			Code:    errCodeInvalidSubnetIDNotFound,
			Message: fmt.Sprintf("The subnet ID '%s' does not exist", req.SubnetID),
		}
	}

	natgw := &NatGateway{
		NatGatewayID: newResourceID(natGatewayIDPrefix),
		SubnetID:     req.SubnetID,
		VpcID:        subnet.VpcID,
		State:        stateAvailable,
		Tags:         []Tag{},
	}

	// Before the Elastic IP address is claimed, which a refusal must not leave.
	address, err := m.subnetIPLocked(subnet, req.PrivateIPAddress)
	if err != nil {
		return nil, err
	}

	if req.ConnectivityType == connectivityTypePrivate {
		natgw.ConnectivityType = connectivityTypePrivate
	} else {
		natgw.ConnectivityType = "public"
		natgw.AllocationID = req.AllocationID

		if err := m.claimNatAddressLocked(req.AllocationID); err != nil {
			return nil, err
		}
	}

	m.NatGateways[natgw.NatGatewayID] = natgw
	m.addNatInterfaceLocked(natgw, subnet, newResourceID(networkInterfaceIDPrefix), address)

	m.saveLocked()

	return m.natGatewayViewLocked(natgw), nil
}

// DescribeNatGateways describes NAT gateways.
func (m *MemoryStorage) DescribeNatGateways(_ context.Context, natgwIDs []string) ([]*NatGateway, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if len(natgwIDs) == 0 {
		natgws := make([]*NatGateway, 0, len(m.NatGateways))
		for _, natgw := range m.NatGateways {
			natgws = append(natgws, m.natGatewayViewLocked(natgw))
		}

		return natgws, nil
	}

	natgws := make([]*NatGateway, 0, len(natgwIDs))

	for _, id := range natgwIDs {
		natgw, exists := m.NatGateways[id]
		if !exists {
			return nil, &Error{
				Code:    "NatGatewayNotFound",
				Message: fmt.Sprintf("The natGateway ID '%s' does not exist", id),
			}
		}

		natgws = append(natgws, m.natGatewayViewLocked(natgw))
	}

	return natgws, nil
}
