package cloudwatch

import (
	"math"
)

// maxValueMagnitude is the largest magnitude a published number may have.
const maxValueMagnitude = 0x1p360

// validateDatum checks what statistics can be computed from. path names the
// datum in an error.
func validateDatum(path string, datum *MetricDatum) error {
	switch {
	case datum.Value != nil:
		return validateNumber(path+".Value", *datum.Value)
	case datum.StatisticValues != nil:
		return validateStatisticSet(path+".StatisticValues", datum.StatisticValues)
	default:
		return validateValues(path, datum.Values, datum.Counts)
	}
}

func validateStatisticSet(path string, set *StatisticSet) error {
	for _, member := range []struct {
		name  string
		value float64
	}{{"SampleCount", set.SampleCount}, {"Sum", set.Sum}, {"Minimum", set.Minimum}, {"Maximum", set.Maximum}} {
		if err := validateNumber(path+"."+member.name, member.value); err != nil {
			return err
		}
	}

	switch {
	case set.SampleCount <= 0:
		return &Error{Code: errInvalidParameter, Message: "The parameter " + path + ".SampleCount must be greater than 0"}
	case set.Maximum < set.Minimum:
		return &Error{Code: errInvalidParameter, Message: "The parameter " + path + ".Maximum must not be less than " + path + ".Minimum"}
	default:
		return nil
	}
}

func validateValues(path string, values, counts []float64) error {
	if len(counts) > 0 && len(counts) != len(values) {
		return &Error{Code: errInvalidParameter, Message: "The parameters " + path + ".Values and " + path + ".Counts must be of the same size"}
	}

	for _, value := range values {
		if err := validateNumber(path+".Values", value); err != nil {
			return err
		}
	}

	for _, count := range counts {
		if err := validateNumber(path+".Counts", count); err != nil {
			return err
		}

		if count < 0 {
			return &Error{Code: errInvalidParameter, Message: "The parameter " + path + ".Counts must not contain negative values"}
		}
	}

	return nil
}

// validateNumber refuses NaN, the infinities and numbers too large to add up.
func validateNumber(path string, value float64) error {
	if math.IsNaN(value) || math.Abs(value) > maxValueMagnitude {
		return &Error{Code: errInvalidParameter, Message: "The parameter " + path + " is not a supported number"}
	}

	return nil
}
