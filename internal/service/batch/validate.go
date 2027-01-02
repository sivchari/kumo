package batch

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// Limits the AWS Batch API reference states.
const (
	maxEntries              = 100
	maxTags                 = 50
	maxTagKeyLength         = 128
	maxTagValueLength       = 256
	maxQueueEnvironments    = 3
	minStateTimeLimit       = 600
	maxStateTimeLimit       = 86400
	maxUpdateTimeoutMinutes = 7200
	maxAttempts             = 10
	maxEvaluateOnExit       = 10
	minTimeoutSeconds       = 60
	maxSchedulingPriority   = 9999
	maxDependencies         = 20
	minArraySize            = 2
	maxArraySize            = 10000
	maxReasonLength         = 1024
	maxComputeReservation   = 99
	maxShareDecaySeconds    = 604800
	minWeightFactor         = 0.0001
	maxWeightFactor         = 999.9999
)

var (
	namePattern            = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
	jobNamePattern         = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$`)
	shareIdentifierPattern = regexp.MustCompile(`^[A-Za-z0-9]{1,255}\*?$`)
)

func refuse(format string, args ...any) error {
	return &Error{Code: errClient, Message: fmt.Sprintf(format, args...)}
}

// required refuses an empty value of a field.
func required(field, value string) error {
	if value == "" {
		return refuse("%s is required", field)
	}

	return nil
}

// checkName refuses a resource name that is missing or does not match pattern.
func checkName(field, name string, pattern *regexp.Regexp) error {
	if err := required(field, name); err != nil {
		return err
	}

	if !pattern.MatchString(name) {
		return refuse("%s must be up to 128 letters, numbers, hyphens and underscores", field)
	}

	return nil
}

// checkValue rewrites *value to the spelling in allowed that it matches, ignoring case, and refuses any other.
// An empty value is left for the caller to require.
func checkValue(field string, value *string, allowed ...string) error {
	if *value == "" {
		return nil
	}

	i := slices.IndexFunc(allowed, func(a string) bool { return strings.EqualFold(a, *value) })
	if i < 0 {
		return refuse("%s must be one of %s", field, strings.Join(allowed, ", "))
	}

	*value = allowed[i]

	return nil
}

// checkRange refuses a value that is set and outside [lowest, highest].
func checkRange[T int32 | int64 | float64](field string, value *T, lowest, highest T) error {
	if value != nil && (*value < lowest || *value > highest) {
		return refuse("%s must be between %v and %v", field, lowest, highest)
	}

	return nil
}

func checkEntries(field string, entries int) error {
	if entries > maxEntries {
		return refuse("%s can have at most %d entries", field, maxEntries)
	}

	return nil
}

func checkTags(tags map[string]string) error {
	if len(tags) > maxTags {
		return refuse("tags can have at most %d entries", maxTags)
	}

	for key, value := range tags {
		if err := checkTagKey(key); err != nil {
			return err
		}

		if utf8.RuneCountInString(value) > maxTagValueLength {
			return refuse("a tag value can be at most %d characters", maxTagValueLength)
		}
	}

	return nil
}

func checkTagKey(key string) error {
	if key == "" || utf8.RuneCountInString(key) > maxTagKeyLength {
		return refuse("a tag key must be 1 to %d characters", maxTagKeyLength)
	}

	return nil
}

func checkRetryStrategy(retry *RetryStrategy) error {
	if retry == nil {
		return nil
	}

	if len(retry.EvaluateOnExit) > maxEvaluateOnExit {
		return refuse("retryStrategy.evaluateOnExit can have at most %d entries", maxEvaluateOnExit)
	}

	if len(retry.EvaluateOnExit) > 0 && retry.Attempts == nil {
		return refuse("retryStrategy.attempts is required with evaluateOnExit")
	}

	return checkRange("retryStrategy.attempts", retry.Attempts, 1, maxAttempts)
}

func checkTimeout(timeout *JobTimeout) error {
	if timeout == nil || timeout.AttemptDurationSeconds == nil || *timeout.AttemptDurationSeconds >= minTimeoutSeconds {
		return nil
	}

	return refuse("timeout.attemptDurationSeconds must be at least %d", minTimeoutSeconds)
}

// checkResourceType checks computeResources.type, if the resources have one.
func checkResourceType(resources document) error {
	value, set := resources["type"]
	if !set {
		return nil
	}

	kind, ok := value.(string)
	if !ok || kind == "" {
		return refuse("computeResources.type must be a string")
	}

	if err := checkValue("computeResources.type", &kind,
		crTypeEC2, crTypeSpot, crTypeFargate, crTypeFargateSpot, crTypeManagedInstances); err != nil {
		return err
	}

	resources["type"] = kind

	return nil
}

func checkQueueEnvironments(order []ComputeEnvironmentOrder) error {
	if len(order) > maxQueueEnvironments {
		return refuse("computeEnvironmentOrder can have at most %d entries", maxQueueEnvironments)
	}

	return nil
}

func checkTimeLimitActions(actions []JobStateTimeLimitAction) error {
	for i := range actions {
		a := &actions[i]

		if a.Action == "" || a.State == "" || a.Reason == "" {
			return refuse("jobStateTimeLimitActions need action, maxTimeSeconds, reason and state")
		}

		if err := checkValue("jobStateTimeLimitActions.action", &a.Action, "CANCEL", "TERMINATE"); err != nil {
			return err
		}

		if err := checkValue("jobStateTimeLimitActions.state", &a.State, JobStatusRunnable); err != nil {
			return err
		}

		if err := checkRange("jobStateTimeLimitActions.maxTimeSeconds",
			&a.MaxTimeSeconds, minStateTimeLimit, maxStateTimeLimit); err != nil {
			return err
		}
	}

	return nil
}

func checkSchedulingDetails(fairshare *FairsharePolicy, quota *QuotaSharePolicy) error {
	if fairshare == nil {
		return nil
	}

	if quota != nil {
		return refuse("only one of fairsharePolicy and quotaSharePolicy can be set")
	}

	if err := checkRange("computeReservation", fairshare.ComputeReservation, 0, maxComputeReservation); err != nil {
		return err
	}

	if s := fairshare.ShareDecaySeconds; s != nil && *s > maxShareDecaySeconds {
		return refuse("shareDecaySeconds can be at most %d", maxShareDecaySeconds)
	}

	for _, share := range fairshare.ShareDistribution {
		if !shareIdentifierPattern.MatchString(share.ShareIdentifier) {
			return refuse("shareIdentifier must be up to 255 letters and numbers, optionally followed by *")
		}

		if err := checkRange("weightFactor", share.WeightFactor, minWeightFactor, maxWeightFactor); err != nil {
			return err
		}
	}

	return nil
}

func (in *CreateComputeEnvironmentInput) validate() error {
	if err := checkName("computeEnvironmentName", in.ComputeEnvironmentName, namePattern); err != nil {
		return err
	}

	if err := required("type", in.Type); err != nil {
		return err
	}

	if err := checkValue("type", &in.Type, CETypeManaged, CETypeUnmanaged); err != nil {
		return err
	}

	switch {
	case in.Type == CETypeManaged && in.ComputeResources == nil:
		return refuse("computeResources is required for MANAGED compute environments")
	case in.Type == CETypeManaged && in.UnmanagedvCpus != nil:
		return refuse("unmanagedvCpus is only supported for UNMANAGED compute environments")
	case in.Type == CETypeUnmanaged && in.ServiceRole == "":
		return refuse("serviceRole is required for UNMANAGED compute environments")
	}

	if err := checkValue("state", &in.State, CEStateEnabled, CEStateDisabled); err != nil {
		return err
	}

	if err := checkResourceType(in.ComputeResources); err != nil {
		return err
	}

	return checkTags(in.Tags)
}

func (in *UpdateComputeEnvironmentInput) validate() error {
	if err := required("computeEnvironment", in.ComputeEnvironment); err != nil {
		return err
	}

	if err := checkValue("state", &in.State, CEStateEnabled, CEStateDisabled); err != nil {
		return err
	}

	if in.UpdatePolicy != nil {
		if err := checkRange("updatePolicy.jobExecutionTimeoutMinutes",
			in.UpdatePolicy.JobExecutionTimeoutMinutes, 1, maxUpdateTimeoutMinutes); err != nil {
			return err
		}
	}

	return checkResourceType(in.ComputeResources)
}

func (in *DeleteComputeEnvironmentInput) validate() error {
	return required("computeEnvironment", in.ComputeEnvironment)
}

func (in *DescribeComputeEnvironmentsInput) validate() error {
	return checkEntries("computeEnvironments", len(in.ComputeEnvironments))
}

func (in *CreateJobQueueInput) validate() error {
	if err := checkName("jobQueueName", in.JobQueueName, namePattern); err != nil {
		return err
	}

	if in.Priority == nil {
		return refuse("priority is required")
	}

	if len(in.ComputeEnvironmentOrder) == 0 {
		return refuse("computeEnvironmentOrder is required")
	}

	if err := checkQueueEnvironments(in.ComputeEnvironmentOrder); err != nil {
		return err
	}

	if err := checkValue("state", &in.State, JQStateEnabled, JQStateDisabled); err != nil {
		return err
	}

	if err := checkTimeLimitActions(in.JobStateTimeLimitActions); err != nil {
		return err
	}

	return checkTags(in.Tags)
}

func (in *UpdateJobQueueInput) validate() error {
	if err := required("jobQueue", in.JobQueue); err != nil {
		return err
	}

	if err := checkQueueEnvironments(in.ComputeEnvironmentOrder); err != nil {
		return err
	}

	if err := checkValue("state", &in.State, JQStateEnabled, JQStateDisabled); err != nil {
		return err
	}

	return checkTimeLimitActions(in.JobStateTimeLimitActions)
}

func (in *DeleteJobQueueInput) validate() error {
	return required("jobQueue", in.JobQueue)
}

func (in *DescribeJobQueuesInput) validate() error {
	return checkEntries("jobQueues", len(in.JobQueues))
}

func (in *RegisterJobDefinitionInput) validate() error {
	if err := checkName("jobDefinitionName", in.JobDefinitionName, namePattern); err != nil {
		return err
	}

	if err := required("type", in.Type); err != nil {
		return err
	}

	if err := checkValue("type", &in.Type, JobDefTypeContainer, JobDefTypeMultinode); err != nil {
		return err
	}

	// The reference also lets nodeProperties stand in for containerProperties in a container definition.
	switch {
	case in.Type == JobDefTypeMultinode && in.NodeProperties == nil:
		return refuse("nodeProperties is required for multinode job definitions")
	case in.ContainerProperties == nil && in.EcsProperties == nil && in.EksProperties == nil && in.NodeProperties == nil:
		return refuse("containerProperties, ecsProperties or eksProperties is required")
	}

	for i := range in.PlatformCapabilities {
		if err := checkValue("platformCapabilities", &in.PlatformCapabilities[i], "EC2", "FARGATE", "MANAGED_INSTANCES"); err != nil {
			return err
		}
	}

	if err := checkRange("schedulingPriority", in.SchedulingPriority, 0, maxSchedulingPriority); err != nil {
		return err
	}

	if err := checkRetryStrategy(in.RetryStrategy); err != nil {
		return err
	}

	if err := checkTimeout(in.Timeout); err != nil {
		return err
	}

	return checkTags(in.Tags)
}

func (in *DeregisterJobDefinitionInput) validate() error {
	return required("jobDefinition", in.JobDefinition)
}

func (in *DescribeJobDefinitionsInput) validate() error {
	return checkEntries("jobDefinitions", len(in.JobDefinitions))
}

func (in *SubmitJobInput) validate() error {
	if err := checkName("jobName", in.JobName, jobNamePattern); err != nil {
		return err
	}

	if err := required("jobDefinition", in.JobDefinition); err != nil {
		return err
	}

	if err := required("jobQueue", in.JobQueue); err != nil {
		return err
	}

	if len(in.DependsOn) > maxDependencies {
		return refuse("dependsOn can have at most %d entries", maxDependencies)
	}

	if in.ArrayProperties != nil {
		if err := checkRange("arrayProperties.size", in.ArrayProperties.Size, minArraySize, maxArraySize); err != nil {
			return err
		}
	}

	if err := checkRange("schedulingPriorityOverride", in.SchedulingPriorityOverride, 0, maxSchedulingPriority); err != nil {
		return err
	}

	if err := checkRetryStrategy(in.RetryStrategy); err != nil {
		return err
	}

	if err := checkTimeout(in.Timeout); err != nil {
		return err
	}

	return checkTags(in.Tags)
}

func (in *DescribeJobsInput) validate() error {
	if len(in.Jobs) == 0 {
		return refuse("jobs is required")
	}

	return checkEntries("jobs", len(in.Jobs))
}

func (in *TerminateJobInput) validate() error {
	if err := required("jobId", in.JobID); err != nil {
		return err
	}

	if err := required("reason", in.Reason); err != nil {
		return err
	}

	if utf8.RuneCountInString(in.Reason) > maxReasonLength {
		return refuse("reason can be at most %d characters", maxReasonLength)
	}

	return nil
}

func (in *CreateSchedulingPolicyInput) validate() error {
	if err := checkName("name", in.Name, namePattern); err != nil {
		return err
	}

	if err := checkSchedulingDetails(in.FairsharePolicy, in.QuotaSharePolicy); err != nil {
		return err
	}

	return checkTags(in.Tags)
}

func (in *UpdateSchedulingPolicyInput) validate() error {
	if err := required("arn", in.ARN); err != nil {
		return err
	}

	return checkSchedulingDetails(in.FairsharePolicy, in.QuotaSharePolicy)
}

func (in *DeleteSchedulingPolicyInput) validate() error {
	return required("arn", in.ARN)
}

func (in *DescribeSchedulingPoliciesInput) validate() error {
	if len(in.ARNs) == 0 {
		return refuse("arns is required")
	}

	return checkEntries("arns", len(in.ARNs))
}

func (in *ListSchedulingPoliciesInput) validate() error {
	return nil
}

func (in *TagResourceInput) validate() error {
	if len(in.Tags) == 0 {
		return refuse("tags is required")
	}

	return checkTags(in.Tags)
}
