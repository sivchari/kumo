package autoscaling

import (
	"slices"
	"time"
)

const (
	// activityHistory is how long after its start an activity is listed.
	activityHistory = 6 * 7 * 24 * time.Hour
	// localTimestamp is a time without a zone, which the filters take as UTC.
	localTimestamp = "2006-01-02T15:04:05"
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
			lower, err = filterTime(filter)
		case filterStartTimeUpper:
			upper, err = filterTime(filter)
		case filterStatus:
			statuses = filter.Values
		default:
			return nil, validationError("Unsupported filter: %s", filter.Name)
		}

		if err != nil {
			return nil, err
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

// filterTime reads the one time a time filter names, in ISO 8601.
func filterTime(filter Filter) (time.Time, error) {
	if len(filter.Values) != 1 {
		return time.Time{}, validationError("Filter %s takes one value", filter.Name)
	}

	t, err := time.Parse(time.RFC3339, filter.Values[0])
	if err != nil {
		t, err = time.Parse(localTimestamp, filter.Values[0])
	}

	if err != nil {
		return time.Time{}, validationError("Invalid timestamp in filter %s", filter.Name)
	}

	return t, nil
}
