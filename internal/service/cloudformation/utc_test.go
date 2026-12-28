package cloudformation

import (
	"testing"
	"time"
)

// The times of the responses end in Z, so they have to be UTC.
func TestConvertToXML_TimesAreUTC(t *testing.T) {
	t.Parallel()

	at := time.Date(2026, 1, 2, 9, 30, 0, 0, time.FixedZone("test", 9*60*60))

	const want = "2026-01-02T00:30:00.000Z"

	stack := &Stack{CreationTime: at, LastUpdatedTime: at, DeletionTime: at}
	full := convertToXMLStack(stack)
	summary := convertToXMLStackSummary(stack)
	resource := convertToXMLStackResource(&StackResource{Timestamp: at})

	for name, got := range map[string]string{
		"stack CreationTime":      full.CreationTime,
		"stack LastUpdatedTime":   full.LastUpdatedTime,
		"stack DeletionTime":      full.DeletionTime,
		"summary CreationTime":    summary.CreationTime,
		"summary LastUpdatedTime": summary.LastUpdatedTime,
		"summary DeletionTime":    summary.DeletionTime,
		"resource Timestamp":      resource.Timestamp,
	} {
		if got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}
