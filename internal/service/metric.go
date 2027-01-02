package service

import "time"

// MetricDatapoint is a datapoint that one service of kumo publishes to
// CloudWatch.
type MetricDatapoint struct {
	MetricName string
	Value      float64
	Timestamp  time.Time
	Unit       string
	Dimensions map[string]string
}
