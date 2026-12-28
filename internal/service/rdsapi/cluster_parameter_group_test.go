package rdsapi

import "testing"

// Every name reported for a cluster has to be one that is accepted back.
func TestDefaultClusterParameterGroup(t *testing.T) {
	t.Parallel()

	tests := []struct {
		engine, version, want string
	}{
		{engine: "aurora-mysql", version: "8.0.mysql_aurora.3.05.2", want: "default.aurora-mysql8.0"},
		{engine: "aurora-postgresql", version: "15.4", want: "default.aurora-postgresql15"},
		{engine: "mysql", version: "8.0.36", want: "default.mysql8.0"},
		{engine: "postgres", version: "16", want: "default.postgres16"},
		{engine: "neptune", version: "1.1.1.0", want: "default.neptune1"},
		{engine: "neptune", version: "1.3.0.0", want: "default.neptune1.3"},
		{engine: "docdb", version: "5.0.0", want: "default.docdb5.0"},
		{engine: "docdb", version: ""},
		{engine: "aurora-mysql", version: "8"},
		{engine: "oracle-ee", version: "19.0"},
	}

	for _, tt := range tests {
		got := DefaultClusterParameterGroup(tt.engine, tt.version)
		if got != tt.want {
			t.Errorf("DefaultClusterParameterGroup(%q, %q) = %q, want %q", tt.engine, tt.version, got, tt.want)
		}

		if _, ok := DefaultClusterParameterGroupFamily(got); ok != (got != "") {
			t.Errorf("DefaultClusterParameterGroupFamily(%q) ok = %v", got, ok)
		}
	}
}
