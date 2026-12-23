package autoscaling

import "math"

// Adjustment types of a scaling policy.
const (
	adjustChangeInCapacity = "ChangeInCapacity"
	adjustExactCapacity    = "ExactCapacity"
	adjustPercentChange    = "PercentChangeInCapacity"
)

// adjustCapacity returns the capacity after the adjustment, before the bounds
// of the group apply.
func adjustCapacity(current int, kind string, adjustment, minMagnitude int) int {
	switch kind {
	case adjustExactCapacity:
		return adjustment
	case adjustPercentChange:
		return current + percentChange(current, adjustment, minMagnitude)
	default:
		return current + adjustment
	}
}

// percentChange rounds a percentage of the capacity to instances as AWS does:
// a fraction below one instance counts as one, and anything larger is rounded
// toward zero.
func percentChange(current, percent, minMagnitude int) int {
	exact := float64(current) * float64(percent) / 100
	change := int(math.Trunc(exact))

	if change == 0 && exact > 0 {
		change = 1
	}

	if change == 0 && exact < 0 {
		change = -1
	}

	switch {
	case percent > 0:
		return max(change, minMagnitude)
	case percent < 0:
		return min(change, -minMagnitude)
	default:
		return 0
	}
}

// stepAdjustment returns the adjustment of the step holding the difference
// between the metric and the breach threshold. A step above the threshold
// includes its lower bound, one below it its upper bound.
func stepAdjustment(steps []StepAdjustment, difference float64) (int, error) {
	for _, step := range steps {
		lower, upper := math.Inf(-1), math.Inf(1)
		if step.MetricIntervalLowerBound != nil {
			lower = *step.MetricIntervalLowerBound
		}

		if step.MetricIntervalUpperBound != nil {
			upper = *step.MetricIntervalUpperBound
		}

		inside := difference >= lower && difference < upper
		if upper <= 0 {
			inside = difference > lower && difference <= upper
		}

		if inside {
			return step.ScalingAdjustment, nil
		}
	}

	return 0, validationError("No step adjustment covers a difference of %g from the breach threshold", difference)
}
