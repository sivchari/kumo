package rdsapi

import "testing"

// namedMember is a NamespaceMember that holds what it is given.
type namedMember struct {
	name  string
	names map[NameKind]map[string]struct{}
}

func (m *namedMember) HoldsName(kind NameKind, id string) bool {
	return HoldsIdentifier(m.names[kind], id)
}

func (m *namedMember) HolderName() string { return m.name }

func (*namedMember) SetNamespace(*Namespace) {}

func TestNamespace_ReserveRename(t *testing.T) {
	t.Parallel()

	const (
		own       = "mine"
		held      = "theirs"
		other     = "unused"
		elsewhere = "another service"
	)

	self := &namedMember{names: map[NameKind]map[string]struct{}{ClusterName: {own: {}}}}
	holder := &namedMember{name: elsewhere, names: map[NameKind]map[string]struct{}{ClusterName: {held: {}, own: {}}}}

	namespace := &Namespace{}
	namespace.Join(self)
	namespace.Join(holder)

	tests := []struct {
		name        string
		kind        NameKind
		current, id string
		want        string
	}{
		{name: "another member's", kind: ClusterName, current: own, id: held, want: elsewhere},
		{name: "another member's in another case", kind: ClusterName, current: own, id: "Theirs", want: elsewhere},
		{name: "another kind", kind: InstanceName, current: own, id: held},
		{name: "nobody's", kind: ClusterName, current: own, id: other},
		{name: "no new identifier", kind: ClusterName, current: own},
		{name: "own name in another case", kind: ClusterName, current: own, id: "MINE"},
	}

	for _, tt := range tests {
		release, got := namespace.ReserveRename(self, tt.kind, tt.current, tt.id)
		release()

		if got != tt.want {
			t.Errorf("%s: holder = %q, want %q", tt.name, got, tt.want)
		}
	}
}

// A service that no namespace was given to takes any identifier.
func TestNamespace_Reserve_Nil(t *testing.T) {
	t.Parallel()

	var namespace *Namespace

	release, holder := namespace.Reserve(&namedMember{}, ClusterName, "any")
	release()

	if holder != "" {
		t.Errorf("holder = %q in a nil namespace", holder)
	}
}

func TestHeldBy(t *testing.T) {
	t.Parallel()

	const holder = "Neptune"

	tests := []struct {
		name, holder string
		own          bool
		want         string
	}{
		{name: "another service", holder: holder, want: " (held by Neptune)"},
		{name: "nobody else"},
		{name: "the service asked too", holder: holder, own: true},
	}

	for _, tt := range tests {
		if got := HeldBy(tt.holder, tt.own); got != tt.want {
			t.Errorf("%s: HeldBy(%q, %v) = %q, want %q", tt.name, tt.holder, tt.own, got, tt.want)
		}
	}
}
