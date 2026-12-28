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
	// HolderName returns the name of the service, as error messages give it.
	HolderName() string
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
// Its locks are taken before the lock of any member, so a member must not hold
// its own while it reserves an identifier or takes a group into use.
type Namespace struct {
	mu      sync.Mutex
	members []NameHolder
	// groups is read-locked while a member takes a group into use and locked
	// while the holder deletes one. It is taken before mu.
	groups sync.RWMutex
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

// Reserve returns the name of a member other than self that holds a resource of
// kind under id, or else "", and keeps every other reservation waiting until
// release is called, which the caller does once its own resource is stored. An
// empty id, and a nil Namespace, reserve nothing.
func (n *Namespace) Reserve(self NameHolder, kind NameKind, id string) (release func(), holder string) {
	if n == nil || id == "" {
		return func() {}, ""
	}

	n.mu.Lock()

	i := slices.IndexFunc(n.members, func(member NameHolder) bool {
		return member != self && member.HoldsName(kind, id)
	})
	if i >= 0 {
		holder = n.members[i].HolderName()
	}

	return n.mu.Unlock, holder
}

// HeldBy returns what an AlreadyExists message adds to say that another service,
// holder, has the identifier, as a describe by the service asked does not find
// it. It adds nothing when no other has it, or own says the service asked does.
func HeldBy(holder string, own bool) string {
	if holder == "" || own {
		return ""
	}

	return " (held by " + holder + ")"
}

// ReserveRename is Reserve for a rename of current to id, which takes no new
// identifier when id is empty or differs from current in case only.
func (n *Namespace) ReserveRename(self NameHolder, kind NameKind, current, id string) (release func(), holder string) {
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
