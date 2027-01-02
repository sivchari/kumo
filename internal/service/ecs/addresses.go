package ecs

import (
	"net/netip"

	"github.com/google/uuid"
)

const (
	attachmentNetworkInterface = "ElasticNetworkInterface"
	attachmentAttached         = "ATTACHED"
	detailSubnet               = "subnetId"
	detailPrivateAddress       = "privateIPv4Address"

	// fallbackBlock holds the addresses of tasks in subnets that EC2 does not
	// have.
	fallbackBlock = "10.0.0.0/16"
	// reservedAddresses are the addresses AWS keeps at the start of a subnet.
	reservedAddresses = 4
)

// addresses hands out the private addresses of the new tasks of the awsvpc mode.
type addresses struct {
	subnets []string
	blocks  map[string]string
	used    map[netip.Addr]bool
}

// subnets returns the subnets that tasks of the configuration go into.
func (c *NetworkConfiguration) subnets() []string {
	if c == nil || c.AwsvpcConfiguration == nil {
		return nil
	}

	return c.AwsvpcConfiguration.Subnets
}

// addressesLocked returns the addresses for tasks of the network configuration,
// blocks being those of its subnets that are known. The caller must hold the
// lock.
func (m *MemoryStorage) addressesLocked(network *NetworkConfiguration, blocks map[string]string) *addresses {
	a := &addresses{subnets: network.subnets(), blocks: blocks, used: map[netip.Addr]bool{}}

	for _, task := range m.Tasks {
		if address, err := netip.ParseAddr(task.privateAddress()); err == nil && task.LastStatus != statusStopped {
			a.used[address] = true
		}
	}

	return a
}

// connect gives the task a network interface in one of the subnets, which the
// number of the task picks. A task without subnets is left as it is.
func (a *addresses) connect(task *Task, number int) {
	if len(a.subnets) == 0 {
		return
	}

	subnet := a.subnets[number%len(a.subnets)]
	address := a.take(a.blocks[subnet])
	id := uuid.New().String()
	task.Attachments = []Attachment{{
		ID:     id,
		Type:   attachmentNetworkInterface,
		Status: attachmentAttached,
		Details: []KeyValuePair{
			{Name: detailSubnet, Value: subnet},
			{Name: detailPrivateAddress, Value: address},
		},
	}}

	for i := range task.Containers {
		task.Containers[i].NetworkInterfaces = []NetworkInterface{{AttachmentID: id, PrivateIPv4Address: address}}
	}
}

// take returns the lowest address of the block that no task has, and the empty
// string when the block is full.
func (a *addresses) take(block string) string {
	prefix, err := netip.ParsePrefix(block)
	if err != nil {
		prefix = netip.MustParsePrefix(fallbackBlock)
	}

	address := prefix.Masked().Addr()
	for range reservedAddresses {
		address = address.Next()
	}

	// The last address of a block is its broadcast address.
	for ; prefix.Contains(address.Next()); address = address.Next() {
		if !a.used[address] {
			a.used[address] = true

			return address.String()
		}
	}

	return ""
}

// privateAddress returns the address of the network interface of the task.
func (t *Task) privateAddress() string {
	for _, attachment := range t.Attachments {
		for _, detail := range attachment.Details {
			if detail.Name == detailPrivateAddress {
				return detail.Value
			}
		}
	}

	return ""
}
