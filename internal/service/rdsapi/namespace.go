package rdsapi

import (
	"slices"
	"strings"
	"sync"
)

// NameKind is a kind of resource whose identifiers RDS, Neptune and DocumentDB
// share.
type NameKind int

// The kinds of resource that have one namespace across the three services. AWS
// documents none for snapshots, so each service keeps its own of those.
const (
	InstanceName NameKind = iota + 1
	ClusterName
)

// NameHolder is a service that holds DB instances and DB clusters in a
// Namespace.
type NameHolder interface {
	// HoldsName reports whether the holder has a resource of kind under the
	// identifier id in any case.
	HoldsName(kind NameKind, id string) bool
}

// NamespaceMember is a NameHolder that can join a Namespace.
type NamespaceMember interface {
	NameHolder
	// SetNamespace sets the Namespace the member reserves identifiers in.
	SetNamespace(namespace *Namespace)
}

// Namespace keeps a member from giving a DB instance or DB cluster an
// identifier that another member uses for the same kind.
//
// Its lock is taken before the lock of any member, so a member must not hold its
// own while it reserves an identifier.
type Namespace struct {
	mu      sync.Mutex
	members []NameHolder
}

// Registered is the Namespace of the services that kumo registers. They join it
// as they register, not when a server is built, as every server shares them.
var Registered = &Namespace{}

// Join makes member a part of n. It must not be called while member serves
// requests.
func (n *Namespace) Join(member NamespaceMember) {
	n.mu.Lock()
	defer n.mu.Unlock()

	n.members = append(n.members, member)
	member.SetNamespace(n)
}

// Reserve reports whether a member other than self holds a resource of kind
// under id, and keeps every other reservation waiting until release is called,
// which the caller does once its own resource is stored. An empty id, and a nil
// Namespace, reserve nothing.
func (n *Namespace) Reserve(self NameHolder, kind NameKind, id string) (release func(), held bool) {
	if n == nil || id == "" {
		return func() {}, false
	}

	n.mu.Lock()

	held = slices.ContainsFunc(n.members, func(member NameHolder) bool {
		return member != self && member.HoldsName(kind, id)
	})

	return n.mu.Unlock, held
}

// ReserveRename is Reserve for a rename of current to id, which takes no new
// identifier when id is empty or differs from current in case only.
func (n *Namespace) ReserveRename(self NameHolder, kind NameKind, current, id string) (release func(), held bool) {
	if strings.EqualFold(current, id) {
		id = ""
	}

	return n.Reserve(self, kind, id)
}

// HoldsIdentifier reports whether resources holds one under the identifier id
// in any case.
func HoldsIdentifier[V any](resources map[string]V, id string) bool {
	_, held := resources[StoredIdentifier(resources, id)]

	return held
}
