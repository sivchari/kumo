package cloudwatch

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"time"
)

const (
	// unitNone is the unit of data published without one.
	unitNone = "None"
	// highResolution is the StorageResolution of a metric kept to the second,
	// and standardResolution, the default, of one kept to the minute.
	highResolution     = 1
	standardResolution = 60
	// maxDistinctValues is how many different values a record keeps for
	// percentiles before only its aggregates remain.
	maxDistinctValues = 1000
	// metricRetention is how long AWS keeps metric data.
	metricRetention = 455 * 24 * time.Hour
)

// MetricRecord is the observations of a metric that share a storage time and a
// unit, from which statistics are computed.
//
// A metric therefore holds at most one record for each minute (second, when of
// high resolution) and unit, however many observations are published.
type MetricRecord struct {
	Timestamp   time.Time    `json:"timestamp"`
	Unit        string       `json:"unit"`
	SampleCount float64      `json:"sampleCount"`
	Sum         float64      `json:"sum"`
	Minimum     float64      `json:"minimum"`
	Maximum     float64      `json:"maximum"`
	Values      []ValueCount `json:"values,omitempty"` // ordered by value
	// Partial reports that some observations are known only in aggregate, so
	// that Values does not describe how they are distributed.
	Partial bool `json:"partial,omitempty"`
}

// ValueCount is how many times a value was observed.
type ValueCount struct {
	Value float64 `json:"value"`
	Count float64 `json:"count"`
}

// UnmarshalJSON also reads the datapoints that snapshots of older versions
// list one by one.
func (m *StoredMetric) UnmarshalJSON(data []byte) error {
	type plain StoredMetric

	var v struct {
		plain
		Datapoints []MetricDatapoint `json:"datapoints"`
	}

	if err := json.Unmarshal(data, &v); err != nil {
		return fmt.Errorf("invalid metric: %w", err)
	}

	*m = StoredMetric(v.plain)

	for _, dp := range v.Datapoints {
		record := MetricRecord{Timestamp: dp.Timestamp.UTC().Truncate(time.Second), Unit: cmp.Or(dp.Unit, unitNone)}
		record.observe(dp.Value, 1)
		m.add(&record)
	}

	return nil
}

// add merges record into the record of its time and unit.
func (m *StoredMetric) add(record *MetricRecord) {
	if record.SampleCount <= 0 {
		return
	}

	i, found := slices.BinarySearchFunc(m.Records, record, func(a MetricRecord, b *MetricRecord) int {
		return cmp.Or(a.Timestamp.Compare(b.Timestamp), cmp.Compare(a.Unit, b.Unit))
	})
	if !found {
		m.Records = slices.Insert(m.Records, i, MetricRecord{Timestamp: record.Timestamp, Unit: record.Unit})
	}

	m.Records[i].merge(record)
}

// dropBefore discards the records older than cutoff.
func (m *StoredMetric) dropBefore(cutoff time.Time) {
	i, _ := slices.BinarySearchFunc(m.Records, cutoff, func(a MetricRecord, b time.Time) int {
		return a.Timestamp.Compare(b)
	})

	m.Records = slices.Delete(m.Records, 0, i)
}

// observe adds count observations of value.
func (r *MetricRecord) observe(value, count float64) {
	if count <= 0 {
		return
	}

	r.merge(&MetricRecord{
		SampleCount: count,
		Sum:         value * count,
		Minimum:     value,
		Maximum:     value,
		Values:      []ValueCount{{Value: value, Count: count}},
	})
}

// merge adds the observations of o.
func (r *MetricRecord) merge(o *MetricRecord) {
	if r.SampleCount == 0 {
		r.Minimum, r.Maximum = o.Minimum, o.Maximum
	}

	r.SampleCount += o.SampleCount
	r.Sum += o.Sum
	r.Minimum = min(r.Minimum, o.Minimum)
	r.Maximum = max(r.Maximum, o.Maximum)
	r.Partial = r.Partial || o.Partial

	for _, v := range o.Values {
		if r.Partial {
			break
		}

		i, found := slices.BinarySearchFunc(r.Values, v.Value, func(a ValueCount, b float64) int {
			return cmp.Compare(a.Value, b)
		})
		if found {
			r.Values[i].Count += v.Count

			continue
		}

		r.Values = slices.Insert(r.Values, i, v)
		r.Partial = len(r.Values) > maxDistinctValues
	}

	if r.Partial {
		r.Values = nil
	}
}

// datumRecord returns the observations that datum, published at now, holds.
func datumRecord(datum *MetricDatum, now time.Time) MetricRecord {
	at := datum.Timestamp.UTC()
	if at.IsZero() {
		at = now.UTC()
	}

	resolution := time.Minute
	if datum.StorageResolution != nil && *datum.StorageResolution == highResolution {
		resolution = time.Second
	}

	record := MetricRecord{Timestamp: at.Truncate(resolution), Unit: cmp.Or(datum.Unit, unitNone)}

	switch {
	case datum.Value != nil:
		record.observe(*datum.Value, 1)
	case datum.StatisticValues != nil:
		record.summarize(datum.StatisticValues)
	default:
		for i, value := range datum.Values {
			count := 1.0
			if len(datum.Counts) > 0 {
				count = datum.Counts[i]
			}

			record.observe(value, count)
		}
	}

	return record
}

// summarize sets the observations of r to those of a statistic set.
func (r *MetricRecord) summarize(set *StatisticSet) {
	// Only a set of equal observations says what each one was.
	if set.Minimum == set.Maximum && set.Sum == set.Minimum*set.SampleCount {
		r.observe(set.Minimum, set.SampleCount)

		return
	}

	r.SampleCount, r.Sum, r.Minimum, r.Maximum = set.SampleCount, set.Sum, set.Minimum, set.Maximum
	r.Partial = true
}
