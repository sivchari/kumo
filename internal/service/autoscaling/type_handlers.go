package autoscaling

import "context"

type adjustmentType struct {
	AdjustmentType string `xml:"AdjustmentType"`
}

type metricCollectionType struct {
	Metric string `xml:"Metric"`
}

type metricGranularity struct {
	Granularity string `xml:"Granularity"`
}

type processType struct {
	ProcessName string `xml:"ProcessName"`
}

type adjustmentTypesResult struct {
	AdjustmentTypes []adjustmentType `xml:"AdjustmentTypes>member"`
}

type notificationTypesResult struct {
	AutoScalingNotificationTypes []string `xml:"AutoScalingNotificationTypes>member"`
}

type lifecycleHookTypesResult struct {
	LifecycleHookTypes []string `xml:"LifecycleHookTypes>member"`
}

type metricCollectionTypesResult struct {
	Metrics       []metricCollectionType `xml:"Metrics>member"`
	Granularities []metricGranularity    `xml:"Granularities>member"`
}

type processTypesResult struct {
	Processes []processType `xml:"Processes>member"`
}

type terminationPolicyTypesResult struct {
	TerminationPolicyTypes []string `xml:"TerminationPolicyTypes>member"`
}

type accountLimitsResult struct {
	MaxNumberOfAutoScalingGroups    int `xml:"MaxNumberOfAutoScalingGroups"`
	MaxNumberOfLaunchConfigurations int `xml:"MaxNumberOfLaunchConfigurations"`
	NumberOfAutoScalingGroups       int `xml:"NumberOfAutoScalingGroups"`
	NumberOfLaunchConfigurations    int `xml:"NumberOfLaunchConfigurations"`
}

func (s *Service) typeOperations() map[string]operation {
	return map[string]operation{
		"DescribeAccountLimits": handle(s.describeAccountLimits),
		"DescribeAdjustmentTypes": constant(&adjustmentTypesResult{AdjustmentTypes: []adjustmentType{
			{adjustChangeInCapacity}, {adjustExactCapacity}, {adjustPercentChange},
		}}),
		"DescribeAutoScalingNotificationTypes": constant(&notificationTypesResult{AutoScalingNotificationTypes: notificationTypes()}),
		"DescribeLifecycleHookTypes": constant(&lifecycleHookTypesResult{
			LifecycleHookTypes: []string{transitionLaunching, transitionTerminating},
		}),
		"DescribeMetricCollectionTypes":  constant(metricCollectionTypes()),
		"DescribeScalingProcessTypes":    constant(processTypes()),
		"DescribeTerminationPolicyTypes": constant(&terminationPolicyTypesResult{TerminationPolicyTypes: terminationPolicyTypes()}),
	}
}

// constant is an operation that always answers the same.
func constant(result any) operation {
	return handle(func(context.Context, *EmptyRequest) (any, error) {
		return result, nil
	})
}

func metricCollectionTypes() *metricCollectionTypesResult {
	result := &metricCollectionTypesResult{Granularities: []metricGranularity{{granularityMinute}}}
	for _, metric := range metricTypes() {
		result.Metrics = append(result.Metrics, metricCollectionType{metric})
	}

	return result
}

func processTypes() *processTypesResult {
	result := &processTypesResult{}
	for _, process := range scalingProcessTypes() {
		result.Processes = append(result.Processes, processType{process})
	}

	return result
}

func (s *Service) describeAccountLimits(ctx context.Context, _ *EmptyRequest) (any, error) {
	groups, configurations := s.storage.CountResources(ctx)

	return &accountLimitsResult{
		MaxNumberOfAutoScalingGroups:    maxGroups,
		MaxNumberOfLaunchConfigurations: maxLaunchConfigurations,
		NumberOfAutoScalingGroups:       groups,
		NumberOfLaunchConfigurations:    configurations,
	}, nil
}
