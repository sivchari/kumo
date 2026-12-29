package ec2

import (
	"context"
	"fmt"
)

// CreateInternetGateway creates a new internet gateway.
func (m *MemoryStorage) CreateInternetGateway(_ context.Context, _ *CreateInternetGatewayRequest) (*InternetGateway, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	igw := &InternetGateway{
		InternetGatewayID: newResourceID("igw-"),
		Attachments:       []InternetGatewayAttachment{},
		Tags:              []Tag{},
	}

	m.InternetGateways[igw.InternetGatewayID] = igw

	m.saveLocked()

	return igw.clone(), nil
}

// AttachInternetGateway attaches an internet gateway to a VPC.
func (m *MemoryStorage) AttachInternetGateway(_ context.Context, igwID, vpcID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	igw, exists := m.InternetGateways[igwID]
	if !exists {
		return &Error{
			Code:    errCodeInvalidInternetGatewayIDNotFound,
			Message: fmt.Sprintf("The internetGateway ID '%s' does not exist", igwID),
		}
	}

	if _, exists := m.Vpcs[vpcID]; !exists {
		return &Error{
			Code:    errCodeInvalidVpcIDNotFound,
			Message: fmt.Sprintf("The vpc ID '%s' does not exist", vpcID),
		}
	}

	// A gateway is attached to one VPC at most, and a VPC has one gateway.
	if len(igw.Attachments) > 0 {
		return &Error{
			Code:    errCodeResourceAlreadyAssociated,
			Message: fmt.Sprintf("resource %s is already attached to network %s", igwID, igw.Attachments[0].VpcID),
		}
	}

	if m.vpcHasInternetGatewayLocked(vpcID) {
		return &Error{
			Code:    errInvalidParameter,
			Message: fmt.Sprintf("Network %s already has an internet gateway attached", vpcID),
		}
	}

	igw.Attachments = append(igw.Attachments, InternetGatewayAttachment{
		VpcID: vpcID,
		State: stateAvailable,
	})

	m.saveLocked()

	return nil
}

// vpcHasInternetGatewayLocked reports whether an internet gateway is attached
// to the VPC.
func (m *MemoryStorage) vpcHasInternetGatewayLocked(vpcID string) bool {
	for _, igw := range m.InternetGateways {
		for _, attachment := range igw.Attachments {
			if attachment.VpcID == vpcID {
				return true
			}
		}
	}

	return false
}

// DetachInternetGateway detaches an internet gateway from a VPC.
func (m *MemoryStorage) DetachInternetGateway(_ context.Context, igwID, vpcID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	igw, exists := m.InternetGateways[igwID]
	if !exists {
		return &Error{
			Code:    errCodeInvalidInternetGatewayIDNotFound,
			Message: fmt.Sprintf("The internetGateway ID '%s' does not exist", igwID),
		}
	}

	for i, attachment := range igw.Attachments {
		if attachment.VpcID == vpcID {
			igw.Attachments = append(igw.Attachments[:i], igw.Attachments[i+1:]...)

			m.saveLocked()

			return nil
		}
	}

	return &Error{
		Code:    "Gateway.NotAttached",
		Message: fmt.Sprintf("Internet gateway '%s' is not attached to vpc '%s'", igwID, vpcID),
	}
}

// DeleteInternetGateway deletes an internet gateway.
func (m *MemoryStorage) DeleteInternetGateway(_ context.Context, igwID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	igw, exists := m.InternetGateways[igwID]
	if !exists {
		return &Error{
			Code:    errCodeInvalidInternetGatewayIDNotFound,
			Message: fmt.Sprintf("The internetGateway ID '%s' does not exist", igwID),
		}
	}

	if len(igw.Attachments) > 0 {
		return &Error{
			Code:    errCodeDependencyViolation,
			Message: fmt.Sprintf("Internet gateway '%s' has attachments and cannot be deleted", igwID),
		}
	}

	delete(m.InternetGateways, igwID)
	m.DeletedRouteTargets[igwID] = true

	m.saveLocked()

	return nil
}

// DescribeInternetGateways describes internet gateways.
func (m *MemoryStorage) DescribeInternetGateways(_ context.Context, igwIDs []string) ([]*InternetGateway, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if len(igwIDs) == 0 {
		igws := make([]*InternetGateway, 0, len(m.InternetGateways))
		for _, igw := range m.InternetGateways {
			igws = append(igws, igw.clone())
		}

		return igws, nil
	}

	igws := make([]*InternetGateway, 0, len(igwIDs))

	for _, id := range igwIDs {
		igw, exists := m.InternetGateways[id]
		if !exists {
			return nil, &Error{
				Code:    errCodeInvalidInternetGatewayIDNotFound,
				Message: fmt.Sprintf("The internetGateway ID '%s' does not exist", id),
			}
		}

		igws = append(igws, igw.clone())
	}

	return igws, nil
}
