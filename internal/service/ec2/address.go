package ec2

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"slices"
	"sort"

	"github.com/sivchari/kumo/internal/service"
)

// Elastic IP address constants.
const (
	domainVPC            = "vpc"
	publicIPv4PoolAmazon = "amazon"

	allocationIDPrefix  = "eipalloc-"
	associationIDPrefix = "eipassoc-"

	errCodeInvalidAllocationIDNotFound  = "InvalidAllocationID.NotFound"
	errCodeInvalidAssociationIDNotFound = "InvalidAssociationID.NotFound"
	errCodeInvalidAddressNotFound       = "InvalidAddress.NotFound"
	errCodeInvalidIPAddressInUse        = "InvalidIPAddress.InUse"
	errCodeResourceAlreadyAssociated    = "Resource.AlreadyAssociated"
	errCodeInvalidParameterCombination  = "InvalidParameterCombination"
	errCodeIncorrectInstanceState       = "IncorrectInstanceState"
	errCodeIncorrectState               = "IncorrectState"
)

// resourceHexLength is the number of hex digits that follow the prefix of an
// EC2 resource ID of the long form.
const resourceHexLength = 17

// newResourceID returns a fresh resource ID of the form "<prefix><17 hex digits>".
func newResourceID(prefix string) string {
	b := make([]byte, (resourceHexLength+1)/2)
	_, _ = rand.Read(b)

	return prefix + hex.EncodeToString(b)[:resourceHexLength]
}

// clone returns a deep copy of the address.
func (a *Address) clone() *Address {
	out := *a

	out.Tags = slices.Clone(a.Tags)

	return &out
}

// AllocateAddress allocates an Elastic IP address to the account. Only the
// VPC domain and the Amazon pool exist: EC2-Classic is retired and kumo holds
// no BYOIP pools.
func (m *MemoryStorage) AllocateAddress(_ context.Context, req *AllocateAddressRequest) (*Address, error) {
	if req.Domain != "" && req.Domain != domainVPC {
		return nil, &Error{
			Code:    errInvalidParameter,
			Message: fmt.Sprintf("Invalid value '%s' for domain. Expected 'vpc'.", req.Domain),
		}
	}

	if req.PublicIPv4Pool != "" && req.PublicIPv4Pool != publicIPv4PoolAmazon {
		return nil, &Error{
			Code:    errInvalidParameter,
			Message: fmt.Sprintf("The public IPv4 pool '%s' does not exist", req.PublicIPv4Pool),
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	group := req.NetworkBorderGroup
	if group == "" {
		group = m.region
	}

	if group != m.region {
		return nil, &Error{
			Code:    errInvalidParameter,
			Message: fmt.Sprintf("Invalid value '%s' for networkBorderGroup", group),
		}
	}

	addr := &Address{
		AllocationID:       newResourceID(allocationIDPrefix),
		PublicIP:           m.newPublicIPLocked(),
		Domain:             domainVPC,
		PublicIPv4Pool:     publicIPv4PoolAmazon,
		NetworkBorderGroup: group,
		Tags:               slices.Clone(req.Tags),
	}

	m.Addresses[addr.AllocationID] = addr

	m.saveLocked()

	return addr.clone(), nil
}

// newPublicIPLocked returns a public IPv4 address no allocation holds. The
// caller must hold the lock.
func (m *MemoryStorage) newPublicIPLocked() string {
	for {
		b := make([]byte, 3)
		_, _ = rand.Read(b)

		ip := fmt.Sprintf("52.%d.%d.%d", b[0], b[1], 1+int(b[2])%254)

		if m.addressByPublicIPLocked(ip) == nil {
			return ip
		}
	}
}

// addressByPublicIPLocked returns the address that holds the public IP. The
// caller must hold the lock.
func (m *MemoryStorage) addressByPublicIPLocked(ip string) *Address {
	for _, a := range m.Addresses {
		if a.PublicIP == ip {
			return a
		}
	}

	return nil
}

// resolveAddressLocked finds the address named by an allocation ID or, for
// the deprecated form, a public IP. The caller must hold the lock.
func (m *MemoryStorage) resolveAddressLocked(allocationID, publicIP string) (*Address, error) {
	if allocationID != "" && publicIP != "" {
		return nil, &Error{
			Code:    errCodeInvalidParameterCombination,
			Message: "You may specify public IP or allocation id, but not both in the same call",
		}
	}

	if allocationID != "" {
		addr, ok := m.Addresses[allocationID]
		if !ok {
			return nil, addressAllocationNotFound(allocationID)
		}

		return addr, nil
	}

	if publicIP == "" {
		return nil, &Error{
			Code:    errCodeMissingParameter,
			Message: "The request must contain the parameter AllocationId",
		}
	}

	if net.ParseIP(publicIP) == nil {
		return nil, &Error{
			Code:    errInvalidParameter,
			Message: fmt.Sprintf("Invalid value '%s' for publicIp. It must be an IPv4 address", publicIP),
		}
	}

	addr := m.addressByPublicIPLocked(publicIP)
	if addr == nil {
		return nil, &Error{
			Code:    errCodeInvalidAddressNotFound,
			Message: fmt.Sprintf("Address '%s' not found.", publicIP),
		}
	}

	return addr, nil
}

func addressAllocationNotFound(id string) error {
	return &Error{
		Code:    errCodeInvalidAllocationIDNotFound,
		Message: fmt.Sprintf("The allocation ID '%s' does not exist", id),
	}
}

// ReleaseAddress releases an Elastic IP address back to the pool. Releasing one
// associated with an instance of the default VPC disassociates it; any other
// association fails the request until it is disassociated.
func (m *MemoryStorage) ReleaseAddress(_ context.Context, allocationID, publicIP, networkBorderGroup string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	addr, err := m.resolveAddressLocked(allocationID, publicIP)
	if err != nil {
		return err
	}

	if networkBorderGroup != "" && networkBorderGroup != addr.NetworkBorderGroup {
		return &Error{
			Code:    errCodeInvalidAddressNotFound,
			Message: fmt.Sprintf("Address '%s' not found.", addr.PublicIP),
		}
	}

	if addr.AssociationID != "" {
		if !m.heldInDefaultVPCLocked(addr) {
			return &Error{
				Code:    errCodeInvalidIPAddressInUse,
				Message: fmt.Sprintf("Address %s is in use.", addr.PublicIP),
			}
		}

		m.detachAddressLocked(addr)
	}

	delete(m.Addresses, addr.AllocationID)

	m.saveLocked()

	return nil
}

// heldInDefaultVPCLocked reports whether the address is associated with an
// instance of the default VPC. The caller must hold the lock.
func (m *MemoryStorage) heldInDefaultVPCLocked(addr *Address) bool {
	inst, ok := m.Instances[addr.InstanceID]

	return ok && m.isDefaultVPCLocked(inst.VpcID)
}

// AssociateAddress associates an Elastic IP address with an instance or a
// network interface and returns the association ID. Repeating an association
// that already holds returns the ID it already has, and an address already
// associated elsewhere is moved unless the request forbids reassociation.
func (m *MemoryStorage) AssociateAddress(_ context.Context, req *AssociateAddressRequest) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	addr, err := m.resolveAddressLocked(req.AllocationID, req.PublicIP)
	if err != nil {
		return "", err
	}

	target, err := m.resolveAssociationTargetLocked(req)
	if err != nil {
		return "", err
	}

	if addr.AssociationID != "" {
		if addr.heldBy(target) {
			return addr.AssociationID, nil
		}

		if req.AllowReassociation != nil && !*req.AllowReassociation {
			return "", &Error{
				Code: errCodeResourceAlreadyAssociated,
				Message: fmt.Sprintf("resource %s is already associated with associate-id %s",
					addr.AllocationID, addr.AssociationID),
			}
		}
	}

	m.bindAddressLocked(addr, target)

	m.saveLocked()

	return addr.AssociationID, nil
}

// heldBy reports whether the address is already associated with the target.
func (a *Address) heldBy(t associationTarget) bool {
	return a.InstanceID == t.instanceID && a.NetworkInterfaceID == t.networkInterfaceID &&
		a.PrivateIPAddress == t.privateIP
}

// bindAddressLocked associates the address with the target under a new
// association ID. An instance or interface holds one Elastic IP address at a
// time, so the address it held before is disassociated and stays allocated. An
// instance also gives up the public IP address EC2 assigned it. The caller must
// hold the lock.
func (m *MemoryStorage) bindAddressLocked(addr *Address, target associationTarget) {
	m.detachAddressLocked(addr)

	for _, other := range m.Addresses {
		if other.AssociationID != "" && other.sharesResource(target) {
			m.detachAddressLocked(other)
		}
	}

	inst, toInstance := m.Instances[target.instanceID]
	if toInstance {
		// Released before the binding, while the address it holds still reads
		// as the one EC2 assigned.
		m.releaseAutoPublicIPLocked(inst)
	}

	addr.AssociationID = newResourceID(associationIDPrefix)
	addr.InstanceID = target.instanceID
	addr.NetworkInterfaceID = target.networkInterfaceID
	addr.NetworkInterfaceOwnerID = target.ownerID
	addr.PrivateIPAddress = target.privateIP

	if toInstance {
		inst.PublicIPAddress = addr.PublicIP
	}
}

// sharesResource reports whether the address is associated with the
// instance or the interface the target names.
func (a *Address) sharesResource(t associationTarget) bool {
	return (t.instanceID != "" && a.InstanceID == t.instanceID) ||
		(t.networkInterfaceID != "" && a.NetworkInterfaceID == t.networkInterfaceID)
}

// associationTarget is the resource an address is associated with.
type associationTarget struct {
	instanceID         string
	networkInterfaceID string
	ownerID            string
	privateIP          string
}

// resolveAssociationTargetLocked validates the instance or network interface
// an AssociateAddress request names. The caller must hold the lock.
func (m *MemoryStorage) resolveAssociationTargetLocked(req *AssociateAddressRequest) (associationTarget, error) {
	switch {
	case req.InstanceID != "" && req.NetworkInterfaceID != "":
		return associationTarget{}, &Error{
			Code: errCodeInvalidParameterCombination,
			Message: "An Elastic IP address is associated with one resource, so instanceId " +
				"and networkInterfaceId may not be given together",
		}
	case req.InstanceID != "":
		inst, ok := m.Instances[req.InstanceID]
		if !ok {
			return associationTarget{}, instanceNotFound(req.InstanceID)
		}

		if inst.State.Code == InstanceStateTerminated || inst.State.Code == InstanceStateShuttingDown {
			return associationTarget{}, instanceStateError(inst.InstanceID, "associated with an Elastic IP address")
		}

		if err := checkPrivateIP(req.PrivateIPAddress, inst.PrivateIPAddress, inst.InstanceID); err != nil {
			return associationTarget{}, err
		}

		return associationTarget{
			instanceID: inst.InstanceID,
			ownerID:    service.AccountID(),
			privateIP:  inst.PrivateIPAddress,
		}, nil
	case req.NetworkInterfaceID != "":
		eni, ok := m.NetworkInterfaces[req.NetworkInterfaceID]
		if !ok {
			return associationTarget{}, networkInterfaceNotFound(req.NetworkInterfaceID)
		}

		if eni.requesterManaged() {
			return associationTarget{}, &Error{
				Code: errCodeOperationNotPermitted,
				Message: fmt.Sprintf("You cannot associate an Elastic IP address with the requester-managed "+
					"network interface '%s'", eni.NetworkInterfaceID),
			}
		}

		if err := checkPrivateIP(req.PrivateIPAddress, eni.PrivateIPAddress, eni.NetworkInterfaceID); err != nil {
			return associationTarget{}, err
		}

		return associationTarget{
			networkInterfaceID: eni.NetworkInterfaceID,
			ownerID:            eni.OwnerID,
			privateIP:          eni.PrivateIPAddress,
		}, nil
	}

	return associationTarget{}, &Error{
		Code: errCodeMissingParameter,
		Message: "The request must contain either the parameter InstanceId or " +
			"the parameter NetworkInterfaceId",
	}
}

// checkPrivateIP rejects a requested private IP the resource does not hold.
// An empty request selects the resource's primary address.
func checkPrivateIP(requested, held, resourceID string) error {
	if requested == "" || requested == held {
		return nil
	}

	return &Error{
		Code:    errInvalidParameter,
		Message: fmt.Sprintf("The private IP address '%s' is not held by '%s'", requested, resourceID),
	}
}

// detachAddressLocked clears the association of an address and the public IP
// the instance reported for it. A running instance that EC2 assigns a public IP
// address gets a new one. The caller must hold the lock.
func (m *MemoryStorage) detachAddressLocked(addr *Address) {
	inst, held := m.Instances[addr.InstanceID]
	if held && inst.PublicIPAddress == addr.PublicIP {
		inst.PublicIPAddress = ""
	}

	addr.AssociationID = ""
	addr.InstanceID = ""
	addr.NetworkInterfaceID = ""
	addr.NetworkInterfaceOwnerID = ""
	addr.PrivateIPAddress = ""

	// A stopped instance gets its address when it starts.
	if held && inst.State.Code == InstanceStateRunning {
		m.renewAutoPublicIPLocked(inst)
	}
}

// DisassociateAddress removes the association an association ID names (or,
// for the deprecated form, the one a public IP holds). The address stays
// allocated.
func (m *MemoryStorage) DisassociateAddress(_ context.Context, associationID, publicIP string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	var addr *Address

	switch {
	case associationID != "" && publicIP != "":
		return &Error{
			Code:    errCodeInvalidParameterCombination,
			Message: "You may specify public IP or association id, but not both in the same call",
		}
	case associationID != "":
		for _, a := range m.Addresses {
			if a.AssociationID == associationID {
				addr = a

				break
			}
		}

		if addr == nil {
			return &Error{
				Code:    errCodeInvalidAssociationIDNotFound,
				Message: fmt.Sprintf("The association ID '%s' does not exist", associationID),
			}
		}
	case publicIP != "":
		var err error

		addr, err = m.resolveAddressLocked("", publicIP)
		if err != nil {
			return err
		}
	default:
		return &Error{
			Code:    errCodeMissingParameter,
			Message: "The request must contain the parameter AssociationId",
		}
	}

	m.detachAddressLocked(addr)

	m.saveLocked()

	return nil
}

// DescribeAddresses describes Elastic IP addresses, in allocation ID order.
// An ID or a public IP the account does not hold fails the whole request.
func (m *MemoryStorage) DescribeAddresses(_ context.Context, allocationIDs, publicIPs []string) ([]*Address, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	for _, id := range allocationIDs {
		if _, ok := m.Addresses[id]; !ok {
			return nil, addressAllocationNotFound(id)
		}
	}

	for _, ip := range publicIPs {
		if m.addressByPublicIPLocked(ip) == nil {
			return nil, &Error{
				Code:    errCodeInvalidAddressNotFound,
				Message: fmt.Sprintf("Address '%s' not found.", ip),
			}
		}
	}

	out := make([]*Address, 0, len(m.Addresses))

	for _, a := range m.Addresses {
		if (len(allocationIDs) > 0 || len(publicIPs) > 0) &&
			!containsString(allocationIDs, a.AllocationID) && !containsString(publicIPs, a.PublicIP) {
			continue
		}

		out = append(out, a.clone())
	}

	sort.Slice(out, func(i, j int) bool { return out[i].AllocationID < out[j].AllocationID })

	return out, nil
}

// releaseInstanceAddressesLocked disassociates the Elastic IP addresses an
// instance holds, as AWS does when the instance terminates. The caller must
// hold the lock.
func (m *MemoryStorage) releaseInstanceAddressesLocked(instanceID string) {
	for _, a := range m.Addresses {
		if a.InstanceID == instanceID {
			m.detachAddressLocked(a)
		}
	}
}
