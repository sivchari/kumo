package cloudwatch

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/sivchari/kumo/internal/service"
)

// PublishMetricData records the datapoints that another service of kumo
// publishes, as PutMetricData records those of a request.
func (s *Service) PublishMetricData(ctx context.Context, namespace string, data []service.MetricDatapoint) error {
	datums := make([]MetricDatum, len(data))

	for i, point := range data {
		datum := MetricDatum{
			MetricName: point.MetricName,
			Timestamp:  jsonTimestamp{point.Timestamp},
			Value:      &point.Value,
			Unit:       point.Unit,
		}

		for _, name := range slices.Sorted(maps.Keys(point.Dimensions)) {
			datum.Dimensions = append(datum.Dimensions, Dimension{Name: name, Value: point.Dimensions[name]})
		}

		datums[i] = datum
	}

	if err := s.storage.PutMetricData(ctx, namespace, datums); err != nil {
		return fmt.Errorf("publish-metric-data failed: %w", err)
	}

	return nil
}
