package ec2

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

// checkTaggedResourcesLocked refuses a list that names an unknown resource, so
// that a tag request changes all of its resources or none. The caller must hold
// the lock.
func (m *MemoryStorage) checkTaggedResourcesLocked(resourceIDs []string) error {
	for _, id := range resourceIDs {
		if _, _, err := m.lookupTagsLocked(id); err != nil {
			return err
		}
	}

	return nil
}

// CreateTags adds or overwrites tags on the listed resources.
func (m *MemoryStorage) CreateTags(_ context.Context, resourceIDs []string, tags []Tag) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if err := m.checkTaggedResourcesLocked(resourceIDs); err != nil {
		return err
	}

	for _, id := range resourceIDs {
		current, _, err := m.lookupTagsLocked(id)
		if err != nil {
			return err
		}

		updated := mergeTags(current, tags)

		if err := m.setTagsLocked(id, updated); err != nil {
			return err
		}
	}

	m.saveLocked()

	return nil
}

// DeleteTags removes the listed tags from the resources. An empty tag list
// removes all tags. A tag with AnyValue matches its key whatever the value.
func (m *MemoryStorage) DeleteTags(_ context.Context, resourceIDs []string, tags []Tag) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if err := m.checkTaggedResourcesLocked(resourceIDs); err != nil {
		return err
	}

	for _, id := range resourceIDs {
		current, _, err := m.lookupTagsLocked(id)
		if err != nil {
			return err
		}

		var updated []Tag
		if len(tags) == 0 {
			updated = nil
		} else {
			updated = removeTags(current, tags)
		}

		if err := m.setTagsLocked(id, updated); err != nil {
			return err
		}
	}

	m.saveLocked()

	return nil
}

// DescribeTags returns all tags across all resources, optionally filtered by
// resource-id or key. Other filters are accepted for compatibility but ignored.
func (m *MemoryStorage) DescribeTags(_ context.Context, filters map[string][]string) ([]TagDescription, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	descriptions := make([]TagDescription, 0)

	for id, getTags := range m.tagSourcesLocked() {
		resourceType := resourceTypeForID(id)

		for _, t := range getTags() {
			descriptions = append(descriptions, TagDescription{
				ResourceID:   id,
				ResourceType: resourceType,
				Key:          t.Key,
				Value:        t.Value,
			})
		}
	}

	slices.SortFunc(descriptions, func(a, b TagDescription) int {
		return strings.Compare(tagDescriptionKey(a), tagDescriptionKey(b))
	})

	return tagDescriptionFilters.apply(descriptions, filters)
}

// lookupTagsLocked returns the current tags and a setter for the resource ID.
// The caller must hold the appropriate lock.
func (m *MemoryStorage) lookupTagsLocked(id string) ([]Tag, func([]Tag), error) {
	if vpc, ok := m.Vpcs[id]; ok {
		return vpc.Tags, func(t []Tag) { vpc.Tags = t }, nil
	}

	if subnet, ok := m.Subnets[id]; ok {
		return subnet.Tags, func(t []Tag) { subnet.Tags = t }, nil
	}

	if igw, ok := m.InternetGateways[id]; ok {
		return igw.Tags, func(t []Tag) { igw.Tags = t }, nil
	}

	if rt, ok := m.RouteTables[id]; ok {
		return rt.Tags, func(t []Tag) { rt.Tags = t }, nil
	}

	if natgw, ok := m.NatGateways[id]; ok {
		return natgw.Tags, func(t []Tag) { natgw.Tags = t }, nil
	}

	if inst, ok := m.Instances[id]; ok {
		return inst.Tags, func(t []Tag) { inst.Tags = t }, nil
	}

	if sg, ok := m.SecurityGroups[id]; ok {
		return sg.Tags, func(t []Tag) { sg.Tags = t }, nil
	}

	if strings.HasPrefix(id, securityGroupRuleIDPrefix) {
		if meta := m.ruleMetaLocked(id); meta != nil {
			return meta.Tags, func(t []Tag) { meta.Tags = t }, nil
		}
	}

	if kp, ok := m.KeyPairs[id]; ok {
		return kp.Tags, func(t []Tag) { kp.Tags = t }, nil
	}

	if addr, ok := m.Addresses[id]; ok {
		return addr.Tags, func(t []Tag) { addr.Tags = t }, nil
	}

	if eni, ok := m.NetworkInterfaces[id]; ok {
		return eni.Tags, func(t []Tag) { eni.Tags = t }, nil
	}

	return m.lookupLaterTagsLocked(id)
}

// lookupLaterTagsLocked is lookupTagsLocked for volumes, snapshots, launch
// templates, network ACLs and VPC endpoints. The caller must hold the
// appropriate lock.
func (m *MemoryStorage) lookupLaterTagsLocked(id string) ([]Tag, func([]Tag), error) {
	if acl, ok := m.NetworkACLs[id]; ok {
		return acl.Tags, func(t []Tag) { acl.Tags = t }, nil
	}

	if vol, ok := m.Volumes[id]; ok {
		return vol.Tags, func(t []Tag) { vol.Tags = t }, nil
	}

	if snap, ok := m.Snapshots[id]; ok {
		return snap.Tags, func(t []Tag) { snap.Tags = t }, nil
	}

	if lt, ok := m.LaunchTemplates[id]; ok {
		return lt.Tags, func(t []Tag) { lt.Tags = t }, nil
	}

	if endpoint, ok := m.VpcEndpoints[id]; ok {
		return endpoint.Tags, func(t []Tag) { endpoint.Tags = t }, nil
	}

	if gateway, ok := m.EgressOnlyInternetGateways[id]; ok {
		return gateway.Tags, func(t []Tag) { gateway.Tags = t }, nil
	}

	return nil, nil, &Error{
		Code:    "InvalidID",
		Message: fmt.Sprintf("The ID '%s' is not valid", id),
	}
}

func (m *MemoryStorage) setTagsLocked(id string, tags []Tag) error {
	_, set, err := m.lookupTagsLocked(id)
	if err != nil {
		return err
	}

	set(tags)

	return nil
}

// tagSourcesLocked returns a map of resource-id to a closure returning that
// resource's tag list. Used to iterate every taggable resource.
func (m *MemoryStorage) tagSourcesLocked() map[string]func() []Tag {
	out := make(map[string]func() []Tag)

	for id, v := range m.Vpcs {
		out[id] = func() []Tag { return v.Tags }
	}

	for id, v := range m.Subnets {
		out[id] = func() []Tag { return v.Tags }
	}

	for id, v := range m.InternetGateways {
		out[id] = func() []Tag { return v.Tags }
	}

	for id, v := range m.RouteTables {
		out[id] = func() []Tag { return v.Tags }
	}

	for id, v := range m.NatGateways {
		out[id] = func() []Tag { return v.Tags }
	}

	for id, v := range m.Instances {
		out[id] = func() []Tag { return v.Tags }
	}

	for id, v := range m.SecurityGroups {
		out[id] = func() []Tag { return v.Tags }
	}

	for id, v := range m.KeyPairs {
		out[id] = func() []Tag { return v.Tags }
	}

	for id, v := range m.Addresses {
		out[id] = func() []Tag { return v.Tags }
	}

	for id, v := range m.NetworkInterfaces {
		out[id] = func() []Tag { return v.Tags }
	}

	m.laterTagSourcesLocked(out)
	m.ruleTagSourcesLocked(out)

	return out
}

// laterTagSourcesLocked adds volumes, snapshots, launch templates, network
// ACLs, VPC endpoints and egress-only internet gateways to the tag sources. The
// caller must hold the lock.
func (m *MemoryStorage) laterTagSourcesLocked(out map[string]func() []Tag) {
	for id, v := range m.EgressOnlyInternetGateways {
		out[id] = func() []Tag { return v.Tags }
	}

	for id, v := range m.VpcEndpoints {
		out[id] = func() []Tag { return v.Tags }
	}

	for id, v := range m.NetworkACLs {
		out[id] = func() []Tag { return v.Tags }
	}

	for id, v := range m.Volumes {
		out[id] = func() []Tag { return v.Tags }
	}

	for id, v := range m.Snapshots {
		out[id] = func() []Tag { return v.Tags }
	}

	for id, v := range m.LaunchTemplates {
		out[id] = func() []Tag { return v.Tags }
	}
}

// Resource types that both TagSpecifications and tag descriptions name.
const (
	resourceTypeKeyPair    = "key-pair"
	resourceTypeNatGateway = "natgateway"
)

// resourceTypePrefixes maps EC2 resource ID prefixes to their resource-type
// strings. Order does not matter; longer-prefix matches are not required since
// EC2 prefixes do not collide.
var resourceTypePrefixes = map[string]string{
	"vpc-":    "vpc",
	"subnet-": "subnet",
	"igw-":    "internet-gateway",
	"rtb-":    "route-table",
	"i-":      "instance",
	"sg-":     "security-group",
	"sgr-":    resourceTypeSecurityGroupRule,
	"key-":    resourceTypeKeyPair,

	natGatewayIDPrefix:       resourceTypeNatGateway,
	allocationIDPrefix:       "elastic-ip",
	networkInterfaceIDPrefix: "network-interface",
	volumeIDPrefix:           "volume",
	snapshotIDPrefix:         "snapshot",
	launchTemplateIDPrefix:   resourceTypeLaunchTemplate,
	networkACLIDPrefix:       resourceTypeNetworkACL,
	vpcEndpointIDPrefix:      resourceTypeVpcEndpoint,

	egressOnlyInternetGatewayIDPrefix: resourceTypeEgressOnlyGateway,
}

// resourceTypeForID maps an EC2 resource ID prefix to its resource-type string.
func resourceTypeForID(id string) string {
	for prefix, rtype := range resourceTypePrefixes {
		if strings.HasPrefix(id, prefix) {
			return rtype
		}
	}

	return ""
}

// mergeTags upserts new tags into existing, replacing values for matching keys.
func mergeTags(existing, incoming []Tag) []Tag {
	merged := make([]Tag, 0, len(existing)+len(incoming))
	merged = append(merged, existing...)

	for _, t := range incoming {
		replaced := false

		for i, e := range merged {
			if e.Key == t.Key {
				merged[i].Value = t.Value
				replaced = true

				break
			}
		}

		if !replaced {
			merged = append(merged, t)
		}
	}

	return merged
}

// removeTags returns existing minus any matches in toRemove. A toRemove entry
// with AnyValue matches all values for that key.
func removeTags(existing, toRemove []Tag) []Tag {
	out := make([]Tag, 0, len(existing))

	for _, e := range existing {
		drop := false

		for _, r := range toRemove {
			if r.Key != e.Key {
				continue
			}

			if r.AnyValue || r.Value == e.Value {
				drop = true

				break
			}
		}

		if !drop {
			out = append(out, e)
		}
	}

	return out
}
