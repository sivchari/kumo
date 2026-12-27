package ec2

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
)

const (
	prefixListIDPrefix                  = "pl-"
	errCodeInvalidPrefixListIDNotFound  = "InvalidPrefixListID.NotFound"
	errCodeInvalidPrefixListIDMalformed = "InvalidPrefixListId.Malformed"
)

// gatewayServiceCidrs are the blocks of the prefix list of each gateway
// endpoint service. They are documentation blocks (RFC 5737), not the
// addresses AWS publishes.
var gatewayServiceCidrs = map[string]string{
	"dynamodb":  "203.0.113.0/24",
	"s3":        "198.51.100.0/24",
	"s3express": "192.0.2.0/24",
}

// prefixListID returns the ID of the prefix list of a gateway endpoint
// service, which is the same on every server.
func prefixListID(serviceName string) string {
	return derivedID(prefixListIDPrefix, serviceName)
}

// DescribePrefixLists returns the prefix lists with the IDs, or all of them
// when none is given. They are those of the gateway endpoint services of the
// region, and of the services that gateway endpoints reach elsewhere.
func (m *MemoryStorage) DescribePrefixLists(_ context.Context, region string, ids []string) ([]*PrefixList, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	lists := make(map[string]*PrefixList)

	add := func(serviceName string) {
		// A gateway service name is "com.amazonaws.<region>.<service>".
		cidr := gatewayServiceCidrs[serviceName[strings.LastIndex(serviceName, ".")+1:]]
		id := prefixListID(serviceName)
		lists[id] = &PrefixList{PrefixListID: id, PrefixListName: serviceName, Cidrs: []string{cidr}}
	}

	for svc := range gatewayServiceCidrs {
		add(awsServicePrefix + region + "." + svc)
	}

	for _, endpoint := range m.VpcEndpoints {
		if endpoint.VpcEndpointType == vpcEndpointTypeGateway {
			add(endpoint.ServiceName)
		}
	}

	if len(ids) == 0 {
		ids = slices.Collect(maps.Keys(lists))
	}

	out := make([]*PrefixList, 0, len(ids))

	for _, id := range ids {
		list, ok := lists[id]
		if !ok {
			return nil, &Error{
				Code:    errCodeInvalidPrefixListIDNotFound,
				Message: fmt.Sprintf("The prefix list ID '%s' does not exist", id),
			}
		}

		out = append(out, list)
	}

	return out, nil
}
