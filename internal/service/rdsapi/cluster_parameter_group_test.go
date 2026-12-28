package rdsapi

import "testing"

// Every name reported for a cluster or an instance has to be one that is
// accepted back.
func TestDefaultParameterGroups(t *testing.T) {
	t.Parallel()

	tests := []struct {
		engine, version, cluster, instance string
	}{
		{engine: "aurora-mysql", version: "8.0.mysql_aurora.3.05.2", cluster: "default.aurora-mysql8.0", instance: "default.aurora-mysql8.0"},
		{engine: "aurora-postgresql", version: "15.4", cluster: "default.aurora-postgresql15", instance: "default.aurora-postgresql15"},
		{engine: "mysql", version: "8.0.36", cluster: "default.mysql8.0", instance: "default.mysql8.0"},
		{engine: "postgres", version: "16", cluster: "default.postgres16", instance: "default.postgres16"},
		{engine: "neptune", version: "1.1.1.0", cluster: "default.neptune1", instance: "default.neptune1"},
		{engine: "neptune", version: "1.3.0.0", cluster: "default.neptune1.3", instance: "default.neptune1.3"},
		{engine: "docdb", version: "5.0.0", cluster: "default.docdb5.0"},
		{engine: "mariadb", version: "11.4.2", instance: "default.mariadb11.4"},
		{engine: "oracle-ee", version: "19.0.0.0.ru-2024-01.rur-2024-01.r1", instance: "default.oracle-ee-19"},
		{engine: "oracle-se2-cdb", version: "19", instance: "default.oracle-se2-cdb-19"},
		{engine: "oracle-ee", version: "12.1.0.2.v1", instance: "default.oracle-ee-12.1"},
		{engine: "postgres", version: "9.6.24", cluster: "default.postgres9.6", instance: "default.postgres9.6"},
		{engine: "aurora-postgresql", version: "9.6", cluster: "default.aurora-postgresql9.6", instance: "default.aurora-postgresql9.6"},
		{engine: "db2-se", version: "11.5.9.0", instance: "default.db2-se-11.5"},
		{engine: "db2-ae", version: "11.5", instance: "default.db2-ae-11.5"},
		{engine: "db2-ce", version: "12.1", instance: "default.db2-ce-12.1"},
		{engine: "sqlserver-ee", version: "15.00.4073.23.v1", instance: "default.sqlserver-ee-15.0"},
		{engine: "aurora-mysql", version: "8"},
		{engine: "mysql", version: ""},
		{engine: "unknown", version: "1.0"},
	}

	for _, tt := range tests {
		got := DefaultClusterParameterGroup(tt.engine, tt.version)
		if got != tt.cluster {
			t.Errorf("DefaultClusterParameterGroup(%q, %q) = %q, want %q", tt.engine, tt.version, got, tt.cluster)
		}

		if _, ok := DefaultClusterParameterGroupFamily(got); ok != (got != "") {
			t.Errorf("DefaultClusterParameterGroupFamily(%q) ok = %v", got, ok)
		}

		got = DefaultParameterGroup(tt.engine, tt.version)
		if got != tt.instance {
			t.Errorf("DefaultParameterGroup(%q, %q) = %q, want %q", tt.engine, tt.version, got, tt.instance)
		}

		if _, ok := DefaultParameterGroupFamily(got); ok != (got != "") {
			t.Errorf("DefaultParameterGroupFamily(%q) ok = %v", got, ok)
		}
	}
}
