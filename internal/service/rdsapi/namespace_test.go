package rdsapi

import "testing"

// namedMember is a NamespaceMember that holds what it is given.
type namedMember struct {
	names map[NameKind]map[string]struct{}
}

func (m *namedMember) HoldsName(kind NameKind, id string) bool {
	return HoldsIdentifier(m.names[kind], id)
}

func (*namedMember) SetNamespace(*Namespace) {}

func TestNamespace_ReserveRename(t *testing.T) {
	t.Parallel()

	const (
		own   = "mine"
		held  = "theirs"
		other = "unused"
	)

	self := &namedMember{names: map[NameKind]map[string]struct{}{ClusterName: {own: {}}}}
	holder := &namedMember{names: map[NameKind]map[string]struct{}{ClusterName: {held: {}, own: {}}}}

	namespace := &Namespace{}
	namespace.Join(self)
	namespace.Join(holder)

	tests := []struct {
		name        string
		kind        NameKind
		current, id string
		want        bool
	}{
		{name: "another member's", kind: ClusterName, current: own, id: held, want: true},
		{name: "another member's in another case", kind: ClusterName, current: own, id: "Theirs", want: true},
		{name: "another kind", kind: InstanceName, current: own, id: held},
		{name: "nobody's", kind: ClusterName, current: own, id: other},
		{name: "no new identifier", kind: ClusterName, current: own},
		{name: "own name in another case", kind: ClusterName, current: own, id: "MINE"},
	}

	for _, tt := range tests {
		release, got := namespace.ReserveRename(self, tt.kind, tt.current, tt.id)
		release()

		if got != tt.want {
			t.Errorf("%s: held = %v, want %v", tt.name, got, tt.want)
		}
	}
}

// A service that no namespace was given to takes any identifier.
func TestNamespace_Reserve_Nil(t *testing.T) {
	t.Parallel()

	var namespace *Namespace

	release, held := namespace.Reserve(&namedMember{}, ClusterName, "any")
	release()

	if held {
		t.Error("held = true in a nil namespace")
	}
}
