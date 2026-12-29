package scheduleexpr

import "testing"

func TestRate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		expr     string
		agreeing bool
		want     bool
	}{
		{expr: "rate(1 minute)", agreeing: true, want: true},
		{expr: "rate(5 minutes)", agreeing: true, want: true},
		{expr: "rate(1 hour)", agreeing: true, want: true},
		{expr: "rate(2 days)", agreeing: true, want: true},
		{expr: "rate(1 minutes)", agreeing: true},
		{expr: "rate(5 minute)", agreeing: true},
		{expr: "rate(1 minutes)", want: true},
		{expr: "rate(5 minute)", want: true},
		{expr: "rate(0 minutes)"},
		{expr: "rate(-1 minutes)"},
		{expr: "rate(1.5 hours)"},
		{expr: "rate(5 weeks)"},
		{expr: "rate(5 minutess)"},
		{expr: "rate(banana)"},
		{expr: "rate(5 minutes"},
		{expr: "every 5 minutes"},
	}

	for _, tt := range tests {
		if got := Rate(tt.expr, tt.agreeing); got != tt.want {
			t.Errorf("Rate(%q, %v) = %v, want %v", tt.expr, tt.agreeing, got, tt.want)
		}
	}
}

func TestAt(t *testing.T) {
	t.Parallel()

	tests := map[string]bool{
		"at(2030-01-02T03:04:05)":   true,
		"at(2030-02-30T03:04:05)":   false,
		"at(2030-01-02T03:04:05Z)":  false,
		"at(2030-01-02T03:04:05.5)": false,
		"at(2030-01-02)":            false,
		"2030-01-02T03:04:05":       false,
	}

	for expr, want := range tests {
		if got := At(expr); got != want {
			t.Errorf("At(%q) = %v, want %v", expr, got, want)
		}
	}
}

// TestCron verifies the wildcards of each field, mostly with the examples of
// the EventBridge guide.
func TestCron(t *testing.T) {
	t.Parallel()

	tests := map[string]bool{
		"cron(0 10 * * ? *)":             true,
		"cron(5,35 14 * * ? *)":          true,
		"cron(0 18 ? * MON-FRI *)":       true,
		"cron(0/15 * * * ? *)":           true,
		"cron(0/30 20-2 ? * MON-FRI *)":  true,
		"cron(15 10 ? * 6L 2019-2022)":   true,
		"cron(0 8 L * ? *)":              true,
		"cron(0 8 L-3 * ? *)":            true,
		"cron(0 8 LW * ? *)":             true,
		"cron(0 8 3W JAN,FEB ? *)":       true,
		"cron(0 8 ? */2 3#2 *)":          true,
		"cron(0 8 ? * mon *)":            true,
		"cron(0 8 * * * *)":              false,
		"cron(0 8 ? * ? *)":              false,
		"cron(0 8 1 * MON *)":            false,
		"cron(60 8 * * ? *)":             false,
		"cron(0 24 * * ? *)":             false,
		"cron(0 8 32 * ? *)":             false,
		"cron(0 8 * 13 ? *)":             false,
		"cron(0 8 ? * 0 *)":              false,
		"cron(0 8 ? * 8 *)":              false,
		"cron(0 8 * * ? 1969)":           false,
		"cron(0 8 ? * 3#6 *)":            false,
		"cron(0 8 ? * 3#1,6#3 *)":        false,
		"cron(0 8 W * ? *)":              false,
		"cron(L 8 * * ? *)":              false,
		"cron(? 8 * * ? *)":              false,
		"cron(0/0 8 * * ? *)":            false,
		"cron(1- 8 * * ? *)":             false,
		"cron(1,,2 8 * * ? *)":           false,
		"cron(0 8 * * ?)":                false,
		"cron(0 8 * * ? * *)":            false,
		"cron(* * * * *)":                false,
		"cron(0 8 * * ? *) and more (1)": false,
	}

	for expr, want := range tests {
		if got := Cron(expr); got != want {
			t.Errorf("Cron(%q) = %v, want %v", expr, got, want)
		}
	}
}
