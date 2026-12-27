package ec2

import (
	"fmt"
	"slices"
	"strings"
)

// endpointServiceOwner owns the endpoint services of AWS.
const endpointServiceOwner = "amazon"

// endpointService is a service that endpoints of one type reach. A service that
// takes gateway and interface endpoints is one of each.
type endpointService struct {
	name, kind, region string
}

// key orders the services by name and tells apart those that share one.
func (s *endpointService) key() string {
	return s.name + " " + s.kind + " " + s.region
}

// endpointServiceFilters are the DescribeVpcEndpointServices filters. The
// services of AWS have no tags.
var endpointServiceFilters = filterTable[*endpointService]{
	held: map[string]func(*endpointService) []string{
		"owner":                      fixedValue[*endpointService](endpointServiceOwner),
		"service-name":               func(s *endpointService) []string { return []string{s.name} },
		"service-region":             func(s *endpointService) []string { return []string{s.region} },
		"service-type":               func(s *endpointService) []string { return []string{s.kind} },
		"supported-ip-address-types": fixedValue[*endpointService](ipAddressTypeIPv4),
	},
	tags: func(*endpointService) []Tag { return nil },
}

// selectEndpointServices returns the services that have one of the names, or all
// of them when none is given, among those of serviceRegions, or of region when
// none is given.
//
// A name that the catalog lacks is that of a service of interface endpoints when
// CreateVpcEndpoint takes it, and an InvalidServiceName error otherwise.
func selectEndpointServices(region string, names, serviceRegions []string) ([]*endpointService, error) {
	if len(serviceRegions) == 0 {
		serviceRegions = []string{region}
	}

	listed := make([][]*endpointService, 0, len(serviceRegions))
	for _, serviceRegion := range slices.Compact(slices.Sorted(slices.Values(serviceRegions))) {
		listed = append(listed, listedEndpointServices(region, serviceRegion))
	}

	all := slices.Concat(listed...)
	if len(names) == 0 {
		return all, nil
	}

	out := slices.DeleteFunc(all, func(s *endpointService) bool { return !slices.Contains(names, s.name) })

	for _, name := range slices.Compact(slices.Sorted(slices.Values(names))) {
		if slices.ContainsFunc(out, func(s *endpointService) bool { return s.name == name }) {
			continue
		}

		serviceRegion := serviceNameRegion(name, region)
		if !slices.Contains(serviceRegions, serviceRegion) ||
			checkEndpointService(vpcEndpointTypeInterface, name, region, serviceRegion) != nil {
			return nil, invalidServiceName(name)
		}

		out = append(out, &endpointService{name: name, kind: vpcEndpointTypeInterface, region: serviceRegion})
	}

	return out, nil
}

// listedEndpointServices returns the services of serviceRegion in the catalog
// that a caller in region can create an endpoint for. Only interface endpoints
// reach another region.
func listedEndpointServices(region, serviceRegion string) []*endpointService {
	var out []*endpointService

	if serviceRegion == region {
		for _, svc := range gatewayServices {
			out = append(out, &endpointService{name: awsServicePrefix + region + "." + svc, kind: vpcEndpointTypeGateway, region: region})
		}
	}

	for _, name := range interfaceServiceNames(serviceRegion) {
		out = append(out, &endpointService{name: name, kind: vpcEndpointTypeInterface, region: serviceRegion})
	}

	return out
}

// interfaceServiceNames returns the names of the services of interface endpoints
// in the region that the catalog lists.
func interfaceServiceNames(region string) []string {
	var chinaPrefixed []string
	if chinaRegion(region) {
		chinaPrefixed = append(strings.Fields(chinaServices), chinaRegionServices[region]...)
	}

	short := strings.Fields(interfaceServices)
	names := make([]string, 0, len(short)+len(regionalServicePatterns)+len(globalServices))

	for _, svc := range short {
		name := awsServicePrefix + region + "." + svc

		if slices.Contains(chinaPrefixed, svc) {
			name = chinaNamePrefix + name

			// The China regions end the name of Transcribe in ".cn" as well.
			if svc == "transcribe" {
				name += ".cn"
			}
		}

		names = append(names, name)
	}

	for _, pattern := range regionalServicePatterns {
		names = append(names, fmt.Sprintf(pattern, region))
	}

	return append(names, globalServices...)
}

// serviceNameRegion returns the region that the service name holds, or fallback
// for a name without one.
func serviceNameRegion(name, fallback string) string {
	labels := strings.Split(name, ".")
	if i := slices.IndexFunc(labels, regionLabel.MatchString); i >= 0 {
		return labels[i]
	}

	return fallback
}
