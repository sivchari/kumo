package autoscaling

import (
	"slices"
	"time"
)

// activityFilter returns the predicate a DescribeScalingActivities request
// selects activities with.
func activityFilter(req *DescribeScalingActivitiesRequest) (func(*Activity) bool, error) {
	var (
		lower, upper time.Time
		statuses     []string
	)

	for _, filter := range req.Filters {
		if len(filter.Values) == 0 {
			return nil, validationError("Filter %s has no values", filter.Name)
		}

		var err error

		switch filter.Name {
		case filterStartTimeLower:
			lower, err = time.Parse(time.RFC3339, filter.Values[0])
		case filterStartTimeUpper:
			upper, err = time.Parse(time.RFC3339, filter.Values[0])
		case filterStatus:
			statuses = filter.Values
		default:
			return nil, validationError("Unsupported filter: %s", filter.Name)
		}

		if err != nil {
			return nil, validationError("Invalid timestamp in filter %s", filter.Name)
		}
	}

	return func(a *Activity) bool {
		switch {
		case req.AutoScalingGroupName != "" && a.AutoScalingGroupName != req.AutoScalingGroupName,
			len(req.ActivityIDs) > 0 && !slices.Contains(req.ActivityIDs, a.ActivityID),
			!req.IncludeDeletedGroups && a.AutoScalingGroupState == groupStateDeleted,
			len(statuses) > 0 && !slices.Contains(statuses, a.StatusCode):
			return false
		}

		return !a.StartTime.Before(lower) && (upper.IsZero() || !a.StartTime.After(upper))
	}, nil
}
