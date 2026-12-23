package autoscaling

import "testing"

func TestValidRecurrence_Fields(t *testing.T) {
	t.Parallel()

	valid := []string{
		"0 20 * * *",
		"30 0 1 1,6,12 *",
		"*/15 8-18 * * MON-FRI",
		"0 0 31 dec 7",
		"5 4 1-15/2 JAN-MAR sun,sat",
	}
	for _, expr := range valid {
		if !validRecurrence(expr) {
			t.Errorf("%q was refused", expr)
		}
	}

	invalid := []string{
		"a b c d e",
		"0 20 * *",
		"0 20 * * * *",
		"60 * * * *",
		"0 24 * * *",
		"0 0 0 * *",
		"0 0 * 13 *",
		"0 0 * * 8",
		"0 0 * * FRI-MON",
		"*/0 * * * *",
		"-1 * * * *",
		"+1 * * * *",
		"1, * * * *",
		"0 0 L * *",
	}
	for _, expr := range invalid {
		if validRecurrence(expr) {
			t.Errorf("%q was accepted", expr)
		}
	}
}
