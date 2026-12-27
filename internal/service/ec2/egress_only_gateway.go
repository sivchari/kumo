package ec2

import (
	"context"
	"fmt"
	"slices"
)

const resourceTypeEgressOnlyGateway = "egress-only-internet-gateway"

// EgressOnlyInternetGateway lets the instances of a VPC reach the internet
// over IPv6 without being reached from it.
type EgressOnlyInternetGateway struct {
	EgressOnlyInternetGatewayID string
	VpcID                       string
	// ClientToken is the token of the creation.
	ClientToken string
	Tags        []Tag
}

// clone returns a deep copy of the gateway.
func (g *EgressOnlyInternetGateway) clone() *EgressOnlyInternetGateway {
	out := *g
	out.Tags = slices.Clone(g.Tags)

	return &out
}

// egressOnlyGatewayFilters are the DescribeEgressOnlyInternetGateways filters,
// which are on tags alone.
var egressOnlyGatewayFilters = filterTable[*EgressOnlyInternetGateway]{
	tags: func(g *EgressOnlyInternetGateway) []Tag { return g.Tags },
}

// CreateEgressOnlyInternetGateway creates a gateway for the VPC. A client token
// that was used before returns its gateway, and is an error for another VPC.
func (m *MemoryStorage) CreateEgressOnlyInternetGateway(_ context.Context, vpcID, clientToken string) (*EgressOnlyInternetGateway, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if clientToken != "" {
		for _, gateway := range m.EgressOnlyInternetGateways {
			if gateway.ClientToken != clientToken {
				continue
			}

			if gateway.VpcID != vpcID {
				return nil, idempotentParameterMismatch()
			}

			return gateway.clone(), nil
		}
	}

	if _, ok := m.Vpcs[vpcID]; !ok {
		return nil, &Error{
			Code:    errCodeInvalidVpcIDNotFound,
			Message: fmt.Sprintf("The vpc ID '%s' does not exist", vpcID),
		}
	}

	gateway := &EgressOnlyInternetGateway{
		EgressOnlyInternetGatewayID: newResourceID(egressOnlyInternetGatewayIDPrefix),
		VpcID:                       vpcID,
		ClientToken:                 clientToken,
		Tags:                        []Tag{},
	}
	m.EgressOnlyInternetGateways[gateway.EgressOnlyInternetGatewayID] = gateway

	m.saveLocked()

	return gateway.clone(), nil
}

// DeleteEgressOnlyInternetGateway deletes a gateway. The routes to it remain,
// as blackhole.
func (m *MemoryStorage) DeleteEgressOnlyInternetGateway(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, ok := m.EgressOnlyInternetGateways[id]; !ok {
		return &Error{
			Code:    errCodeInvalidGatewayIDNotFound,
			Message: fmt.Sprintf("The gateway ID '%s' does not exist", id),
		}
	}

	delete(m.EgressOnlyInternetGateways, id)
	m.DeletedRouteTargets[id] = true

	m.saveLocked()

	return nil
}

// DescribeEgressOnlyInternetGateways returns the gateways with the IDs, or all
// of them when none is given. An ID without a gateway selects nothing: the
// Terraform provider takes an empty result, and handles no error here, when a
// gateway is gone.
func (m *MemoryStorage) DescribeEgressOnlyInternetGateways(_ context.Context, ids []string) ([]*EgressOnlyInternetGateway, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	out := make([]*EgressOnlyInternetGateway, 0, len(m.EgressOnlyInternetGateways))

	for id, gateway := range m.EgressOnlyInternetGateways {
		if len(ids) == 0 || slices.Contains(ids, id) {
			out = append(out, gateway.clone())
		}
	}

	return out, nil
}

// checkNoEgressOnlyGatewaysLocked reports a dependency violation while the VPC
// has an egress-only internet gateway. The caller must hold the lock.
func (m *MemoryStorage) checkNoEgressOnlyGatewaysLocked(vpcID string) error {
	for _, gateway := range m.EgressOnlyInternetGateways {
		if gateway.VpcID == vpcID {
			return vpcDependencyViolation()
		}
	}

	return nil
}
