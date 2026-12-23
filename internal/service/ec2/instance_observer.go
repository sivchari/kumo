package ec2

import "context"

// AvailabilityZoneNames returns the names of the availability zones of the
// region kumo emulates.
func AvailabilityZoneNames() []string {
	zones := zonesInRegion(regionFromEnv())

	names := make([]string, len(zones))
	for i, zone := range zones {
		names[i] = zone.Name
	}

	return names
}

// OnInstanceStateChange registers a function to call after a request stopped
// or terminated instances, so that a service that manages them can react
// before the caller looks again. It is called without any EC2 lock held and
// must be set before the service serves requests.
func (s *Service) OnInstanceStateChange(observe func(ctx context.Context, instanceIDs []string)) {
	s.observeStateChange = observe
}

func (s *Service) instanceStateChanged(ctx context.Context, instanceIDs []string) {
	if s.observeStateChange != nil {
		s.observeStateChange(ctx, instanceIDs)
	}
}
