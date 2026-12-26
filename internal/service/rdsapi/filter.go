package rdsapi

import (
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// Names of the filters of the describe calls.
const (
	filterCloneGroupID        = "clone-group-id"
	filterDBClusterID         = "db-cluster-id"
	filterDBClusterResourceID = "db-cluster-resource-id"
	filterDBClusterSnapshotID = "db-cluster-snapshot-id"
	filterDBInstanceID        = "db-instance-id"
	filterDBSnapshotID        = "db-snapshot-id"
	filterDbiResourceID       = "dbi-resource-id"
	filterDomain              = "domain"
	filterEngine              = "engine"
	filterSnapshotType        = "snapshot-type"
)

// FilterTarget is what the filters of a describe call compare their values with.
type FilterTarget struct {
	ARN string
	ID  string
	// ClusterID names the cluster an instance belongs to, or a cluster itself.
	ClusterID string
	Engine    string
	// ResourceID is the DbiResourceId of an instance.
	ResourceID string
	// SnapshotID and SnapshotType are those of a snapshot, whose other fields
	// name what it was taken of.
	SnapshotID   string
	SnapshotType string
}

// Filters are the "Filters.Filter.N" of a describe call.
type Filters []filter

type filter struct {
	name   string
	values []string
}

// InstanceFilters returns the filters of a DescribeDBInstances request, or an
// InvalidParameterValue error if one has a name the API reference does not list.
//
// Neptune and DocumentDB take the same names as RDS, since AWS serves the three
// as one API.
func InstanceFilters(form url.Values) (Filters, error) {
	return readFilters(form, filterDBClusterID, filterDBInstanceID, filterDbiResourceID, filterDomain, filterEngine)
}

// ClusterFilters is InstanceFilters for DescribeDBClusters.
func ClusterFilters(form url.Values) (Filters, error) {
	return readFilters(form, filterCloneGroupID, filterDBClusterID, filterDBClusterResourceID, filterDomain, filterEngine)
}

// SnapshotFilters is InstanceFilters for DescribeDBSnapshots.
func SnapshotFilters(form url.Values) (Filters, error) {
	return readFilters(form, filterDBInstanceID, filterDBSnapshotID, filterDbiResourceID, filterEngine, filterSnapshotType)
}

// ClusterSnapshotFilters is InstanceFilters for DescribeDBClusterSnapshots.
func ClusterSnapshotFilters(form url.Values) (Filters, error) {
	return readFilters(form, filterDBClusterID, filterDBClusterSnapshotID, filterEngine, filterSnapshotType)
}

func readFilters(form url.Values, supported ...string) (Filters, error) {
	var filters Filters

	for n := 1; ; n++ {
		prefix := "Filters.Filter." + strconv.Itoa(n)
		if !form.Has(prefix + ".Name") {
			return filters, nil
		}

		f := filter{name: form.Get(prefix + ".Name")}
		if !slices.Contains(supported, f.name) {
			return nil, codedError(codeInvalidParameterValue, "Unrecognized filter name: "+f.name)
		}

		for m := 1; form.Has(prefix + ".Values.Value." + strconv.Itoa(m)); m++ {
			f.values = append(f.values, form.Get(prefix+".Values.Value."+strconv.Itoa(m)))
		}

		filters = append(filters, f)
	}
}

// Match reports whether target has, for every filter, one of its values.
func (filters Filters) Match(target *FilterTarget) bool {
	for _, f := range filters {
		if !slices.ContainsFunc(f.values, func(value string) bool { return target.has(f.name, value) }) {
			return false
		}
	}

	return true
}

func (t *FilterTarget) has(name, value string) bool {
	switch name {
	case filterDBClusterID:
		return t.ClusterID != "" && equalsAny(value, t.ClusterID, clusterARN(t.ARN, t.ClusterID))
	case filterDBInstanceID:
		return equalsAny(value, t.ID, t.ARN)
	case filterDbiResourceID:
		return t.ResourceID != "" && value == t.ResourceID
	case filterEngine:
		return value == t.Engine
	case filterDBSnapshotID, filterDBClusterSnapshotID:
		return equalsAny(value, t.SnapshotID)
	case filterSnapshotType:
		return value == t.SnapshotType
	default:
		// kumo has no domains, clone groups or cluster resource IDs.
		return false
	}
}

// equalsAny reports whether value is one of the identifiers or ARNs, which AWS
// matches without regard to case.
func equalsAny(value string, identifiers ...string) bool {
	return slices.ContainsFunc(identifiers, func(id string) bool { return strings.EqualFold(value, id) })
}

// clusterARN returns the ARN of the cluster id in the region and account of the
// resource arn names, or "" if arn is not an ARN.
func clusterARN(arn, id string) string {
	parts := strings.Split(arn, ":")
	if len(parts) != arnParts {
		return ""
	}

	parts[arnParts-2], parts[arnParts-1] = ARNTypeCluster, id

	return strings.Join(parts, ":")
}
