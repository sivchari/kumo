package rdsapi

import (
	"maps"
	"slices"
	"strings"
)

// GroupKind is a kind of group that RDS holds and that the DB instances and DB
// clusters of Neptune and DocumentDB use too.
type GroupKind int

// The kinds of group that RDS refuses to delete while they are used.
const (
	SubnetGroup GroupKind = iota + 1
	ParameterGroup
	ClusterParameterGroup
)

// GroupHolder is a member of a Namespace that holds groups the others can name.
type GroupHolder interface {
	// HoldsGroup reports whether the member holds the group of kind called
	// name, in any case.
	HoldsGroup(kind GroupKind, name string) bool
}

// UseGroup reports whether a member other than self can name the group of kind
// called name, and keeps LockGroups waiting until release is called. It is false
// only when a member holds groups and none holds this one. A nil Namespace has
// every group.
func (n *Namespace) UseGroup(self NameHolder, kind GroupKind, name string) (release func(), found bool) {
	if n == nil {
		return func() {}, true
	}

	n.groups.RLock()

	n.mu.Lock()
	defer n.mu.Unlock()

	found = true

	for _, member := range n.members {
		if holder, ok := member.(GroupHolder); ok && member != self {
			if holder.HoldsGroup(kind, name) {
				return n.groups.RUnlock, true
			}

			found = false
		}
	}

	return n.groups.RUnlock, found
}

// LockGroups keeps members from taking a group into use until release is called,
// so that its holder can delete it. It is taken before any other lock of n or of
// a member.
func (n *Namespace) LockGroups() (release func()) {
	if n == nil {
		return func() {}
	}

	n.groups.Lock()

	return n.groups.Unlock
}

// GroupUser is a member of a Namespace whose DB instances and DB clusters can
// use the groups that another member holds.
type GroupUser interface {
	// GroupUser describes a DB instance or DB cluster of the member that uses
	// the group name, in any case, or returns "".
	GroupUser(kind GroupKind, name string) string
}

// GroupUser returns what a member other than self says uses the group name, or
// "" when none does or n is nil. As Reserve does, it locks the members after n,
// so a member must not hold its own lock while it asks.
func (n *Namespace) GroupUser(self NameHolder, kind GroupKind, name string) string {
	if n == nil {
		return ""
	}

	n.mu.Lock()
	defer n.mu.Unlock()

	for _, member := range n.members {
		if user, ok := member.(GroupUser); ok && member != self {
			if description := user.GroupUser(kind, name); description != "" {
				return description
			}
		}
	}

	return ""
}

// GroupNamer is a DB instance or DB cluster whose settings name groups.
type GroupNamer interface {
	// Names reports whether the settings name the group name, in any case.
	Names(kind GroupKind, name string) bool
}

// Names reports whether s names the group name as its subnet group or its
// cluster parameter group, as kind says.
func (s *ClusterSettings) Names(kind GroupKind, name string) bool {
	switch kind {
	case SubnetGroup:
		return sameName(s.DBSubnetGroupName, name)
	case ClusterParameterGroup:
		return sameName(s.DBClusterParameterGroupName, name)
	case ParameterGroup:
	}

	return false
}

// Names reports whether s names the group name as its subnet group or its
// parameter group, as kind says.
func (s *InstanceSettings) Names(kind GroupKind, name string) bool {
	switch kind {
	case SubnetGroup:
		return sameName(s.DBSubnetGroupName, name)
	case ParameterGroup:
		return sameName(s.DBParameterGroupName, name)
	case ClusterParameterGroup:
	}

	return false
}

// sameName reports whether set is name in any case.
func sameName(set *string, name string) bool {
	return set != nil && strings.EqualFold(*set, name)
}

// DescribeGroupUser describes the first DB instance, or failing that the first DB
// cluster, by identifier, that names the group name, or returns "".
func DescribeGroupUser[I, C GroupNamer](instances map[string]I, clusters map[string]C, kind GroupKind, name string) string {
	for _, id := range slices.Sorted(maps.Keys(instances)) {
		if instances[id].Names(kind, name) {
			return "DB instance: " + id
		}
	}

	for _, id := range slices.Sorted(maps.Keys(clusters)) {
		if clusters[id].Names(kind, name) {
			return "DB cluster: " + id
		}
	}

	return ""
}
