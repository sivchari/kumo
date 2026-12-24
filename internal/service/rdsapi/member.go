package rdsapi

// defaultPromotionTier is the promotion tier of a DB instance given none.
const defaultPromotionTier = 1

// ClusterMember is a DB instance of a DB cluster.
type ClusterMember struct {
	DBInstanceIdentifier          string
	IsClusterWriter               bool
	DBClusterParameterGroupStatus string
	// PromotionTier is nil unless the service describing the cluster fills it
	// in from the instance.
	PromotionTier *int32
}

// AddMember returns members with the instance id added, as the writer if it is
// the only one.
func AddMember(members []ClusterMember, id string) []ClusterMember {
	return append(members, ClusterMember{
		DBInstanceIdentifier:          id,
		IsClusterWriter:               len(members) == 0,
		DBClusterParameterGroupStatus: StatusInSync,
	})
}

// RemoveMember returns a copy of members without the instance id.
//
// If id was the writer, the remaining member with the lowest promotion tier,
// the earliest to join among equals, takes over. tier returns the promotion
// tier of an instance, or nil if it was given none.
func RemoveMember(members []ClusterMember, id string, tier func(id string) *int32) []ClusterMember {
	remaining := make([]ClusterMember, 0, len(members))
	removedWriter := false

	for _, member := range members {
		if member.DBInstanceIdentifier == id {
			removedWriter = member.IsClusterWriter

			continue
		}

		remaining = append(remaining, member)
	}

	if !removedWriter || len(remaining) == 0 {
		return remaining
	}

	tierOf := func(member ClusterMember) int32 {
		if t := tier(member.DBInstanceIdentifier); t != nil {
			return *t
		}

		return defaultPromotionTier
	}

	next := 0
	for i := range remaining {
		if tierOf(remaining[i]) < tierOf(remaining[next]) {
			next = i
		}
	}

	remaining[next].IsClusterWriter = true

	return remaining
}

// RenameMember renames the member oldID of members to newID in place.
func RenameMember(members []ClusterMember, oldID, newID string) {
	for i := range members {
		if members[i].DBInstanceIdentifier == oldID {
			members[i].DBInstanceIdentifier = newID
		}
	}
}
