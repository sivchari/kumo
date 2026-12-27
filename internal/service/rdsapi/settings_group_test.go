package rdsapi

import "testing"

// The names of the groups a request sets are kept in lowercase.
func TestSettings_Merge_LowercasesGroupNames(t *testing.T) {
	t.Parallel()

	name := "My-Group"

	var cluster ClusterSettings

	cluster.Merge(&ClusterSettings{DBClusterParameterGroupName: &name, DBSubnetGroupName: &name})

	var instance InstanceSettings

	instance.Merge(&InstanceSettings{DBParameterGroupName: &name, DBSubnetGroupName: &name})

	for _, got := range []*string{
		cluster.DBClusterParameterGroupName, cluster.DBSubnetGroupName,
		instance.DBParameterGroupName, instance.DBSubnetGroupName,
	} {
		if got == nil || *got != "my-group" {
			t.Errorf("name = %v, want my-group", got)
		}
	}

	if name != "My-Group" {
		t.Errorf("Merge changed its input to %q", name)
	}
}
