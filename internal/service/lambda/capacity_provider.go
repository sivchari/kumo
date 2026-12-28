package lambda

import "regexp"

// The documented limits of a capacity provider configuration.
// https://docs.aws.amazon.com/lambda/latest/api/API_LambdaManagedInstancesCapacityProviderConfig.html
const (
	maxCapacityProviderARNLength  = 140
	minMemoryGiBPerVCPU           = 2.0
	maxMemoryGiBPerVCPU           = 8.0
	maxConcurrencyPerEnvironments = 1600
)

var capacityProviderARN = regexp.MustCompile(`^arn:aws[a-zA-Z-]*:lambda:[a-z]{2}((-gov)|(-iso([a-z]?)))?-[a-z]+-\d:\d{12}:capacity-provider:[a-zA-Z0-9_-]+$`)

// checkCapacityProvider refuses a configuration that does not name a capacity
// provider or has a value outside what is documented. config may be nil.
func checkCapacityProvider(config *CapacityProviderConfig) error {
	if config == nil {
		return nil
	}

	managed := config.LambdaManagedInstancesCapacityProviderConfig
	if managed == nil {
		return invalidSetting("LambdaManagedInstancesCapacityProviderConfig is required")
	}

	if arn := managed.CapacityProviderArn; len(arn) > maxCapacityProviderARNLength || !capacityProviderARN.MatchString(arn) {
		return invalidSetting("%q is not a capacity provider ARN", arn)
	}

	if m := managed.ExecutionEnvironmentMemoryGiBPerVCpu; m != nil && (*m < minMemoryGiBPerVCPU || *m > maxMemoryGiBPerVCPU) {
		return invalidSetting("ExecutionEnvironmentMemoryGiBPerVCpu must be between %g and %g",
			minMemoryGiBPerVCPU, maxMemoryGiBPerVCPU)
	}

	return checkRange("PerExecutionEnvironmentMaxConcurrency",
		managed.PerExecutionEnvironmentMaxConcurrency, 1, maxConcurrencyPerEnvironments)
}
