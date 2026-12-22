package acmpca

import (
	"testing"
	"time"
	_ "time/tzdata"
)

func TestResolveValidity_Types(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, time.January, 31, 12, 0, 0, 0, time.UTC)

	tests := []struct {
		name  string
		kind  string
		value int64
		want  time.Time
	}{
		{name: "days", kind: validityDays, value: 30, want: time.Date(2026, time.March, 2, 12, 0, 0, 0, time.UTC)},
		{name: "months", kind: validityMonths, value: 2, want: time.Date(2026, time.March, 31, 12, 0, 0, 0, time.UTC)},
		{name: "years", kind: validityYears, value: 10, want: time.Date(2036, time.January, 31, 12, 0, 0, 0, time.UTC)},
		{name: "absolute", kind: validityAbsolute, value: 0, want: time.Unix(0, 0).UTC()},
		{name: "end date UTCTime this century", kind: validityEndDate, value: 491231235959, want: time.Date(2049, time.December, 31, 23, 59, 59, 0, time.UTC)},
		{name: "end date UTCTime last century", kind: validityEndDate, value: 500101000000, want: time.Date(1950, time.January, 1, 0, 0, 0, 0, time.UTC)},
		{name: "end date GeneralizedTime", kind: validityEndDate, value: 20500101000000, want: time.Date(2050, time.January, 1, 0, 0, 0, 0, time.UTC)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := resolveValidity(&Validity{Type: tt.kind, Value: &tt.value}, now)
			if err != nil {
				t.Fatalf("resolveValidity: %v", err)
			}

			if !got.Equal(tt.want) {
				t.Errorf("got %s, want %s", got, tt.want)
			}
		})
	}
}

func TestResolveValidity_DaylightSaving(t *testing.T) {
	t.Parallel()

	newYork, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatalf("load location: %v", err)
	}

	// Daylight saving ends there on 1 November 2026.
	now := time.Date(2026, time.October, 31, 12, 0, 0, 0, newYork)
	week := int64(7)

	got, err := resolveValidity(&Validity{Type: validityDays, Value: &week}, now)
	if err != nil {
		t.Fatalf("resolveValidity: %v", err)
	}

	if span := got.Sub(now); span != maxShortLivedValidity {
		t.Errorf("7 days span %s", span)
	}
}

func TestResolveValidity_Invalid(t *testing.T) {
	t.Parallel()

	one, zero, huge, short := int64(1), int64(0), int64(1<<40), int64(123)

	tests := []struct {
		name     string
		validity *Validity
	}{
		{name: "missing", validity: nil},
		{name: "no value", validity: &Validity{Type: validityDays}},
		{name: "unknown type", validity: &Validity{Type: "WEEKS", Value: &one}},
		{name: "zero span", validity: &Validity{Type: validityDays, Value: &zero}},
		{name: "huge span", validity: &Validity{Type: validityYears, Value: &huge}},
		{name: "short end date", validity: &Validity{Type: validityEndDate, Value: &short}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if _, err := resolveValidity(tt.validity, time.Now()); err == nil {
				t.Error("expected an error")
			}
		})
	}
}
