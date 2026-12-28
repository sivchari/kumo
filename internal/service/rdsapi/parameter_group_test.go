package rdsapi

import "testing"

// The engines whose default group the integration tests do not reach, each with
// its own way of naming the family.
func TestDefaultParameterGroup_FamilyOfEngine(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct{ engine, version, want string }{
		{"postgres", "16.3", "default.postgres16"},
		{"mariadb", "11.4.2", "default.mariadb11.4"},
		{"oracle-ee", "19.0.0.0.ru-2024-01.rur-2024-01.r1", "default.oracle-ee-19"},
		{"db2-se", "11.5.9.0", "default.db2-se-11.5"},
		{"sqlserver-ee", "15.00.4073.23.v1", "default.sqlserver-ee-15.0"},
		{"neptune", "1.1.1.0", "default.neptune1"},
	} {
		if got := DefaultParameterGroup(tt.engine, tt.version); got != tt.want {
			t.Errorf("DefaultParameterGroup(%q, %q) = %q, want %q", tt.engine, tt.version, got, tt.want)
		}
	}
}
