package organizations

import (
	"encoding/json"
	"testing"
	"time"
)

func TestMemoryStorage_ReopensItsSnapshot(t *testing.T) {
	t.Parallel()

	dataDir := t.TempDir()
	first := NewMemoryStorage(WithDataDir(dataDir))

	if _, err := first.CreateOrganization(t.Context(), ""); err != nil {
		t.Fatalf("CreateOrganization: %v", err)
	}

	status, err := first.CreateAccount(t.Context(), &CreateAccountInput{AccountName: "kept", Email: "kept@example.com"})
	if err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}

	created, err := first.DescribeAccount(t.Context(), status.AccountID)
	if err != nil {
		t.Fatalf("DescribeAccount: %v", err)
	}

	if err := first.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	loaded, err := NewMemoryStorage(WithDataDir(dataDir)).DescribeAccount(t.Context(), status.AccountID)
	if err != nil {
		t.Fatalf("DescribeAccount after reopening: %v", err)
	}

	want, got := mustMarshal(t, created), mustMarshal(t, loaded)
	if got != want {
		t.Errorf("account = %s, want %s", got, want)
	}
}

func TestAWSTimestamp_UnmarshalJSON(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		data string
		want time.Time
	}{
		"whole seconds": {data: `1767323045`, want: time.Unix(1767323045, 0)},
		"a fraction":    {data: `1767323045.5`, want: time.Unix(1767323045, 500000000)},
		"the zero time": {data: `null`, want: time.Time{}},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var got AWSTimestamp
			if err := json.Unmarshal([]byte(tt.data), &got); err != nil {
				t.Fatalf("Unmarshal: %v", err)
			}

			if !got.Equal(tt.want) {
				t.Errorf("time = %v, want %v", got.Time, tt.want)
			}

			if again := mustMarshal(t, got); again != tt.data {
				t.Errorf("marshalled again = %s, want %s", again, tt.data)
			}
		})
	}
}

func mustMarshal(t *testing.T, v any) string {
	t.Helper()

	data, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	return string(data)
}
