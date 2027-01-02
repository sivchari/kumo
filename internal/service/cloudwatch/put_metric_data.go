package cloudwatch

import (
	"fmt"
	"math"
	"time"
)

// Limits of PutMetricData.
const (
	maxMetricData = 1000
	maxValues     = 150
	maxDimensions = 30

	maxDatumAge   = 14 * 24 * time.Hour
	maxDatumAhead = 2 * time.Hour

	// maxValueMagnitude is the largest magnitude a published number may have.
	maxValueMagnitude = 0x1p360
)

func validateMetricData(metricData []MetricDatum, now time.Time) error {
	if len(metricData) > maxMetricData {
		return &Error{Code: errInvalidParameter, Message: fmt.Sprintf(
			"The collection MetricData must not have a size greater than %d", maxMetricData)}
	}

	for i := range metricData {
		if err := validateDatum(fmt.Sprintf("MetricData.member.%d", i+1), &metricData[i], now); err != nil {
			return err
		}
	}

	return nil
}

// validateDatum checks one datum, named path in an error.
func validateDatum(path string, datum *MetricDatum, now time.Time) error {
	if datum.MetricName == "" {
		return &Error{Code: errMissingParameter, Message: "The parameter " + path + ".MetricName is required"}
	}

	for _, err := range []error{
		validateDimensions(path+".Dimensions", datum.Dimensions),
		validateTimestamp(path+".Timestamp", datum.Timestamp.Time, now),
		validateUnit(path+".Unit", datum.Unit),
		validateStorageResolution(path+".StorageResolution", datum.StorageResolution),
		validateObservations(path, datum),
	} {
		if err != nil {
			return err
		}
	}

	return nil
}

func validateDimensions(path string, dimensions []Dimension) error {
	if len(dimensions) > maxDimensions {
		return &Error{Code: errInvalidParameter, Message: fmt.Sprintf(
			"The collection %s must not have a size greater than %d", path, maxDimensions)}
	}

	names := make(map[string]bool, len(dimensions))

	for _, d := range dimensions {
		switch {
		case d.Name == "" || d.Value == "":
			return &Error{Code: errInvalidParameter, Message: "Each of " + path + " requires a Name and a Value"}
		case names[d.Name]:
			return &Error{Code: errInvalidParameter, Message: fmt.Sprintf("%s holds the dimension %q twice", path, d.Name)}
		}

		names[d.Name] = true
	}

	return nil
}

// validateTimestamp refuses a time AWS does not accept data for. The zero time
// stands for now.
func validateTimestamp(path string, at, now time.Time) error {
	switch {
	case at.IsZero():
		return nil
	case at.Before(now.Add(-maxDatumAge)):
		return &Error{Code: errInvalidParameter, Message: "The parameter " + path + " must specify a time within the past two weeks"}
	case at.After(now.Add(maxDatumAhead)):
		return &Error{Code: errInvalidParameter, Message: "The parameter " + path + " must specify a time no more than two hours in the future"}
	default:
		return nil
	}
}

func validateStorageResolution(path string, resolution *int32) error {
	if resolution != nil && *resolution != highResolution && *resolution != standardResolution {
		return &Error{Code: errInvalidParameter, Message: fmt.Sprintf(
			"The parameter %s must be %d or %d", path, highResolution, standardResolution)}
	}

	return nil
}

// validateObservations checks the numbers of a datum, which come in exactly
// one of three shapes, or none.
func validateObservations(path string, datum *MetricDatum) error {
	shapes := 0

	for _, present := range []bool{datum.Value != nil, datum.StatisticValues != nil, len(datum.Values) > 0} {
		if present {
			shapes++
		}
	}

	switch {
	case shapes > 1:
		return &Error{Code: errInvalidCombination, Message: "Only one of " + path + ".Value, .Values and .StatisticValues can be set"}
	case len(datum.Counts) > 0 && len(datum.Values) == 0:
		return &Error{Code: errInvalidCombination, Message: "The parameter " + path + ".Counts requires " + path + ".Values"}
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
	if len(values) > maxValues {
		return &Error{Code: errInvalidParameter, Message: fmt.Sprintf(
			"The collection %s.Values must not have a size greater than %d", path, maxValues)}
	}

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
