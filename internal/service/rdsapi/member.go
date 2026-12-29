package rdsapi

import "slices"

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

// XMLClusterMembers is the XML list of the DB instances of a DB cluster.
type XMLClusterMembers struct {
	Items []XMLClusterMember `xml:"DBClusterMember"`
}

// XMLClusterMember is the XML representation of a ClusterMember.
type XMLClusterMember struct {
	DBInstanceIdentifier          string `xml:"DBInstanceIdentifier"`
	IsClusterWriter               bool   `xml:"IsClusterWriter"`
	DBClusterParameterGroupStatus string `xml:"DBClusterParameterGroupStatus,omitempty"`
	PromotionTier                 *int32 `xml:"PromotionTier,omitempty"`
}

// XMLMembers returns the XML list of members.
func XMLMembers(members []ClusterMember) XMLClusterMembers {
	items := make([]XMLClusterMember, 0, len(members))
	for _, member := range members {
		items = append(items, XMLClusterMember(member))
	}

	return XMLClusterMembers{Items: items}
}

// XMLEndpoint is the XML representation of the endpoint of a DB instance.
type XMLEndpoint struct {
	Address      string `xml:"Address"`
	Port         int32  `xml:"Port"`
	HostedZoneID string `xml:"HostedZoneId,omitempty"`
}

// AddMember returns members with the instance id added, as the writer if none of
// them is.
func AddMember(members []ClusterMember, id string) []ClusterMember {
	return append(members, ClusterMember{
		DBInstanceIdentifier:          id,
		IsClusterWriter:               !slices.ContainsFunc(members, isWriter),
		DBClusterParameterGroupStatus: StatusInSync,
	})
}

// RemoveMember returns a copy of members without the instance id, promoting
// another to writer as EnsureWriter does.
func RemoveMember(members []ClusterMember, id string, tier func(id string) *int32) []ClusterMember {
	remaining := make([]ClusterMember, 0, len(members))

	for _, member := range members {
		if member.DBInstanceIdentifier != id {
			remaining = append(remaining, member)
		}
	}

	EnsureWriter(remaining, tier)

	return remaining
}

// EnsureWriter makes one of members the writer, in place, if none is.
//
// The member with the lowest promotion tier, the earliest to join among equals,
// takes over. tier returns the promotion tier of an instance, or nil if it was
// given none. Data saved by earlier versions can hold a cluster with members but
// no writer.
func EnsureWriter(members []ClusterMember, tier func(id string) *int32) {
	if len(members) == 0 || slices.ContainsFunc(members, isWriter) {
		return
	}

	tierOf := func(member ClusterMember) int32 {
		if t := tier(member.DBInstanceIdentifier); t != nil {
			return *t
		}

		return defaultPromotionTier
	}

	next := 0
	for i := range members {
		if tierOf(members[i]) < tierOf(members[next]) {
			next = i
		}
	}

	members[next].IsClusterWriter = true
}

func isWriter(member ClusterMember) bool { return member.IsClusterWriter }

// RenameMember renames the member oldID of members to newID in place.
func RenameMember(members []ClusterMember, oldID, newID string) {
	for i := range members {
		if members[i].DBInstanceIdentifier == oldID {
			members[i].DBInstanceIdentifier = newID
		}
	}
}
