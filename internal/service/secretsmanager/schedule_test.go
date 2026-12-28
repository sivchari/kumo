package secretsmanager

import (
	"errors"
	"testing"
	"time"
)

const (
	rateDaily     = "rate(1 day)"
	rateFourHours = "rate(4 hours)"
	cronEighth    = "cron(0 /8 * * ? *)"
)

func TestParseSchedule_Valid(t *testing.T) {
	t.Parallel()

	for _, expr := range []string{
		rateFourHours,
		rateDaily,
		"rate(10 days)",
		"rate(999 days)",
		"cron(0 4/12 * * ? *)",
		cronEighth,
		"cron(0 16 1,15 * ? *)",
		"cron(0 8 ? * MON-FRI *)",
		"cron(0 1 ? 1/3 SUN#1 *)",
		"cron(0 17 L * ? *)",
		"cron(0 0 ? 1/11 2#1 *)",
		"cron(0 18 ? * SATL *)",
		"cron(0 0 ? * L *)",
	} {
		if _, err := parseSchedule(expr); err != nil {
			t.Errorf("parseSchedule(%q) = %v, want ok", expr, err)
		}
	}
}

func TestParseSchedule_Invalid(t *testing.T) {
	t.Parallel()

	for _, expr := range []string{
		"",
		"every day",
		"rate(3 hours)",
		"rate(1000 days)",
		"rate(0 days)",
		"rate(5 minutes)",
		"cron(30 8 * * ? *)",
		"cron(0 8 * * * *)",
		"cron(0 8 1 * 2 *)",
		"cron(0 8 * * ? 2026)",
		"cron(0 25 * * ? *)",
		"cron(0 8 * * ?)",
		"cron(0 8 * 13 ? *)",
		"cron(0 8 ? * FUNDAY *)",
		"cron(0 8 ? * SUN#9 *)",
	} {
		if _, err := parseSchedule(expr); err == nil {
			t.Errorf("parseSchedule(%q) succeeded, want an error", expr)
		}
	}
}

// scheduleNow is a Wednesday, 2026-01-14 10:30 UTC.
var scheduleNow = time.Date(2026, time.January, 14, 10, 30, 0, 0, time.UTC)

type nextRotationCase struct {
	name  string
	rules *RotationRules
	want  time.Time
}

// nextRotationCases lists schedules and their next window after scheduleNow.
func nextRotationCases() []nextRotationCase {
	now := scheduleNow

	return []nextRotationCase{
		{
			name:  "automatic days counts from now",
			rules: &RotationRules{AutomaticallyAfterDays: 10},
			want:  now.AddDate(0, 0, 10),
		},
		{
			name:  "rate in hours rounds down to the hour",
			rules: &RotationRules{ScheduleExpression: "rate(6 hours)"},
			want:  time.Date(2026, time.January, 14, 16, 0, 0, 0, time.UTC),
		},
		{
			name:  "rate in days starts at midnight",
			rules: &RotationRules{ScheduleExpression: "rate(2 days)"},
			want:  time.Date(2026, time.January, 16, 0, 0, 0, 0, time.UTC),
		},
		{
			name:  "daily cron later today",
			rules: &RotationRules{ScheduleExpression: "cron(0 16 * * ? *)"},
			want:  time.Date(2026, time.January, 14, 16, 0, 0, 0, time.UTC),
		},
		{
			name:  "daily cron already passed rolls to tomorrow",
			rules: &RotationRules{ScheduleExpression: "cron(0 8 * * ? *)"},
			want:  time.Date(2026, time.January, 15, 8, 0, 0, 0, time.UTC),
		},
		{
			name:  "weekday cron",
			rules: &RotationRules{ScheduleExpression: "cron(0 18 ? * SAT *)"},
			want:  time.Date(2026, time.January, 17, 18, 0, 0, 0, time.UTC),
		},
		{"a lone L is Saturday", &RotationRules{ScheduleExpression: "cron(0 0 ? * L *)"}, time.Date(2026, time.January, 17, 0, 0, 0, 0, time.UTC)},
		{
			name:  "first and fifteenth of the month",
			rules: &RotationRules{ScheduleExpression: "cron(0 16 1,15 * ? *)"},
			want:  time.Date(2026, time.January, 15, 16, 0, 0, 0, time.UTC),
		},
		{
			name:  "last day of the month",
			rules: &RotationRules{ScheduleExpression: "cron(0 17 L * ? *)"},
			want:  time.Date(2026, time.January, 31, 17, 0, 0, 0, time.UTC),
		},
		{
			name:  "first Sunday of the month",
			rules: &RotationRules{ScheduleExpression: "cron(0 0 ? * SUN#1 *)"},
			want:  time.Date(2026, time.February, 1, 0, 0, 0, 0, time.UTC),
		},
		{
			name:  "last Friday of the month",
			rules: &RotationRules{ScheduleExpression: "cron(0 9 ? * FRIL *)"},
			want:  time.Date(2026, time.January, 30, 9, 0, 0, 0, time.UTC),
		},
		{
			name:  "every ten hours from 2am",
			rules: &RotationRules{ScheduleExpression: "cron(0 2/10 * * ? *)"},
			want:  time.Date(2026, time.January, 14, 12, 0, 0, 0, time.UTC),
		},
	}
}

func TestNextRotation(t *testing.T) {
	t.Parallel()

	for _, tt := range nextRotationCases() {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := nextRotation(tt.rules, scheduleNow)
			if got == nil || !got.Equal(tt.want) {
				t.Errorf("nextRotation() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestNextRotation_NoSchedule(t *testing.T) {
	t.Parallel()

	for _, rules := range []*RotationRules{nil, {}, {Duration: "2h"}} {
		if got := nextRotation(rules, time.Now()); got != nil {
			t.Errorf("nextRotation(%+v) = %v, want nil", rules, got)
		}
	}
}

func TestPutSecretValue_RebasesNextRotation(t *testing.T) {
	t.Parallel()

	// A manual update counts as a rotation, whatever defines the schedule.
	tests := []struct {
		name  string
		rules *RotationRules
		want  time.Time
	}{
		{name: "days", rules: &RotationRules{AutomaticallyAfterDays: 10}, want: time.Date(2026, time.January, 19, 10, 30, 0, 0, time.UTC)},
		{name: "rate", rules: &RotationRules{ScheduleExpression: "rate(10 days)"}, want: time.Date(2026, time.January, 19, 0, 0, 0, 0, time.UTC)},
		{name: "cron keeps its calendar", rules: &RotationRules{ScheduleExpression: "cron(0 0 1 * ? *)"}, want: time.Date(2026, time.February, 1, 0, 0, 0, 0, time.UTC)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			now := time.Date(2026, time.January, 4, 10, 30, 0, 0, time.UTC)
			store := NewMemoryStorage("", WithClock(func() time.Time { return now }))
			newTestSecret(t, store)

			if _, err := store.RotateSecret(t.Context(), &RotateSecretRequest{
				SecretID: testName, RotationLambdaARN: lambdaARN, RotationRules: tt.rules, RotateImmediately: new(bool),
			}); err != nil {
				t.Fatal(err)
			}

			now = now.AddDate(0, 0, 5)

			secret, _, err := store.PutSecretValue(t.Context(), testName, tokenV2, "two", nil, nil)
			if err != nil {
				t.Fatal(err)
			}

			if secret.NextRotationDate == nil || !secret.NextRotationDate.Equal(tt.want) {
				t.Errorf("NextRotationDate = %v, want %v", secret.NextRotationDate, tt.want)
			}
		})
	}
}

func TestValidateRotationRules_Limits(t *testing.T) {
	t.Parallel()

	const (
		rateInHours = "Rate in hour should be least 4 and less than 24."
		invalid     = "Invalid schedule expression."
		window      = "The rotation window must not extend into the next rotation window or the next UTC day."
		tooSmall    = "The rotation window can be as small as one hour."
	)

	tests := []struct {
		schedule, duration string
		days               int64
		want               string
	}{
		// CDK's default, and what the Terraform fixture sends.
		{schedule: "rate(30 days)"},
		{schedule: "cron(0 4 * * ? *)", duration: "2h"},
		{days: 30},
		{schedule: "rate(23 hours)"},
		{schedule: "rate(3 hours)", want: rateInHours},
		{schedule: "rate(24 hours)", want: rateInHours},
		{schedule: "cron(30 1 ? * SUN *)", want: invalid},
		{schedule: "cron(0 0 1 * ? 2030)", want: invalid},
		{schedule: "cron(0 */1 * * ? *)", want: invalid},
		{schedule: "cron(0 1,4 * * ? *)", want: invalid},
		{schedule: "cron(0 1,5 * * ? *)"},
		{schedule: "cron(0 0/7 * * ? *)"},
		{schedule: rateFourHours, duration: "4h"},
		{schedule: rateFourHours, duration: "5h", want: window},
		{schedule: rateDaily, duration: "24h"},
		{schedule: rateDaily, duration: "25h", want: window},
		{days: 30, duration: "24h"},
		{days: 30, duration: "25h", want: window},
		{schedule: "cron(0 22 * * ? *)", duration: "2h"},
		{schedule: "cron(0 22 * * ? *)", duration: "3h", want: window},
		{schedule: cronEighth, duration: "8h"},
		{schedule: cronEighth, duration: "9h", want: window},
		{schedule: rateDaily, duration: "0h", want: tooSmall},
	}

	for _, tt := range tests {
		rules := &RotationRules{ScheduleExpression: tt.schedule, Duration: tt.duration, AutomaticallyAfterDays: tt.days}
		got := ""

		var sErr *SecretError
		if err := validateRotationRules(rules); errors.As(err, &sErr) {
			got = sErr.Message
		}

		if got != tt.want {
			t.Errorf("validateRotationRules(%+v) = %q, want %q", *rules, got, tt.want)
		}
	}
}

// Rules stored before the limits were checked keep their schedule.
func TestNextRotation_StoredRateOutsideTheLimits(t *testing.T) {
	t.Parallel()

	if got := nextRotation(&RotationRules{ScheduleExpression: "rate(48 hours)"}, scheduleNow); got == nil {
		t.Error("nextRotation() = nil, want the next window")
	}
}

func TestValidateRotationRules(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		rules   *RotationRules
		wantErr bool
	}{
		{name: "nil", rules: nil},
		{name: "days", rules: &RotationRules{AutomaticallyAfterDays: 30}},
		{name: "schedule with duration", rules: &RotationRules{ScheduleExpression: rateDaily, Duration: "3h"}},
		{name: "days and schedule together", rules: &RotationRules{AutomaticallyAfterDays: 30, ScheduleExpression: rateDaily}, wantErr: true},
		{name: "days out of range", rules: &RotationRules{AutomaticallyAfterDays: 1001}, wantErr: true},
		{name: "negative days", rules: &RotationRules{AutomaticallyAfterDays: -1}, wantErr: true},
		{name: "duration without unit", rules: &RotationRules{ScheduleExpression: rateDaily, Duration: "3"}, wantErr: true},
		{name: "duration too long", rules: &RotationRules{ScheduleExpression: rateDaily, Duration: "100h"}, wantErr: true},
		{name: "bad schedule", rules: &RotationRules{ScheduleExpression: "soon"}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if err := validateRotationRules(tt.rules); (err != nil) != tt.wantErr {
				t.Errorf("validateRotationRules() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}
