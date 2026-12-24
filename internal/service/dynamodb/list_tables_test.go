package dynamodb

import (
	"fmt"
	"math"
	"testing"
)

func TestListTables_HugeLimitWithStartName(t *testing.T) {
	t.Parallel()

	m := NewMemoryStorage("http://localhost:4566")

	// One more table than the largest page, after the start name.
	for i := range 102 {
		newBackupTestTable(t, m, fmt.Sprintf("t%03d", i))
	}

	names, last, err := m.ListTables(t.Context(), "t000", math.MaxInt)
	if err != nil {
		t.Fatal(err)
	}

	if len(names) != 100 || last != "t100" {
		t.Errorf("got %d tables and last name %q, want 100 and t100", len(names), last)
	}
}
