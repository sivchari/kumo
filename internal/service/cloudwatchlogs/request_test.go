package cloudwatchlogs

import "testing"

func TestDescribePageSize_Accepted(t *testing.T) {
	t.Parallel()

	limit := func(v int32) *int32 { return &v }

	tests := []struct {
		name  string
		limit *int32
		want  int
	}{
		{name: "absent", want: 50},
		{name: "smallest", limit: limit(1), want: 1},
		{name: "largest", limit: limit(50), want: 50},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got, err := describePageSize(tt.limit); err != nil || got != tt.want {
				t.Errorf("describePageSize() = %d, %v, want %d", got, err, tt.want)
			}
		})
	}
}
