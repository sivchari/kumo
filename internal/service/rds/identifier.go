package rds

import (
	"cmp"
	"strings"
)

// storedIdentifier returns the key under which resources holds what the
// identifier id names, or, if it holds nothing by that name, id as AWS would
// store it.
//
// AWS matches the identifiers of DB instances, clusters and snapshots without
// regard to case and stores them in lowercase. Data saved by earlier versions
// keeps the case it was given, so an exact match wins over one that differs in
// case only.
func storedIdentifier[V any](resources map[string]V, id string) string {
	lower := strings.ToLower(id)

	for _, key := range []string{id, lower} {
		if _, ok := resources[key]; ok {
			return key
		}
	}

	var match string

	for key := range resources {
		if strings.EqualFold(key, id) && (match == "" || key < match) {
			match = key
		}
	}

	return cmp.Or(match, lower)
}

// storedInstanceInputLocked returns a copy of input with the identifiers it
// names in their stored form. The caller must hold m.mu.
func (m *MemoryStorage) storedInstanceInputLocked(input *CreateDBInstanceInput) *CreateDBInstanceInput {
	stored := *input
	stored.DBInstanceIdentifier = storedIdentifier(m.Instances, input.DBInstanceIdentifier)
	stored.DBClusterIdentifier = storedIdentifier(m.Clusters, input.DBClusterIdentifier)

	return &stored
}

// storedClusterInputLocked is storedInstanceInputLocked for a DB cluster.
func (m *MemoryStorage) storedClusterInputLocked(input *CreateDBClusterInput) *CreateDBClusterInput {
	stored := *input
	stored.DBClusterIdentifier = storedIdentifier(m.Clusters, input.DBClusterIdentifier)

	return &stored
}

// matchesIdentifier is matchesParam for a parameter holding an identifier.
func matchesIdentifier(want, identifier string) bool {
	return want == "" || strings.EqualFold(want, identifier)
}
