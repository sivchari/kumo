package rdsapi

import (
	"slices"
	"testing"
)

func TestAddMember_ClusterWithoutWriter(t *testing.T) {
	t.Parallel()

	members := AddMember([]ClusterMember{{DBInstanceIdentifier: "reader"}}, "joining")
	if members[0].IsClusterWriter || !members[1].IsClusterWriter {
		t.Errorf("members = %+v, want only the joining one to be the writer", members)
	}
}

func TestRemoveMember_Writer(t *testing.T) {
	t.Parallel()

	const writer, first, second = "writer", "first", "second"

	tier := func(value int32) *int32 { return &value }

	tests := []struct {
		name    string
		removed string
		tiers   map[string]*int32
		want    string
	}{
		{name: "lowest tier takes over", removed: writer, tiers: map[string]*int32{first: tier(2), second: tier(0)}, want: second},
		{name: "earliest of equal tiers takes over", removed: writer, tiers: map[string]*int32{first: tier(3), second: tier(3)}, want: first},
		{name: "no tier counts as one", removed: writer, tiers: map[string]*int32{first: tier(2)}, want: second},
		{name: "removing a reader keeps the writer", removed: first, tiers: map[string]*int32{second: tier(0)}, want: writer},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			members := AddMember(AddMember(AddMember(nil, writer), first), second)
			before := slices.Clone(members)

			var writers []string

			for _, member := range RemoveMember(members, tt.removed, func(id string) *int32 { return tt.tiers[id] }) {
				if member.IsClusterWriter {
					writers = append(writers, member.DBInstanceIdentifier)
				}
			}

			if !slices.Equal(writers, []string{tt.want}) {
				t.Errorf("writers = %v, want %s", writers, tt.want)
			}

			if !slices.Equal(members, before) {
				t.Errorf("RemoveMember changed its argument to %+v", members)
			}
		})
	}
}
