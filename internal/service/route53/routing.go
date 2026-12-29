package route53

import (
	"fmt"
	"net/http"
	"slices"
)

// errCodeInvalidInput is the code Route 53 returns for a request that is not
// valid whatever the zone holds.
const errCodeInvalidInput = "InvalidInput"

// The routing policies, named after the element of a record set that selects
// them. A record set with none is a simple one.
const (
	policyWeighted     = "Weight"
	policyLatency      = "Region"
	policyFailover     = "Failover"
	policyGeolocation  = "GeoLocation"
	policyGeoproximity = "GeoProximityLocation"
	policyIPBased      = "CidrRoutingConfig"
	policyAZAffinity   = "AZAffinity"
	policyMultivalue   = "MultiValueAnswer"
)

// unroutedTypes are the record types that no routing policy lists among its
// valid values.
var unroutedTypes = []string{typeNS, typeSOA, "DS"}

// invalidInput returns an InvalidInput error.
func invalidInput(format string, args ...any) error {
	return &apiError{http.StatusBadRequest, errCodeInvalidInput, fmt.Sprintf(format, args...)}
}

// invalidChange returns an InvalidChangeBatch error.
func invalidChange(format string, args ...any) error {
	return &apiError{http.StatusBadRequest, errCodeInvalidChangeBatch, fmt.Sprintf(format, args...)}
}

// routingPolicies returns the routing policies the record set names.
func routingPolicies(rrset *ResourceRecordSet) []string {
	var policies []string

	for _, policy := range []struct {
		name  string
		named bool
	}{
		{policyWeighted, rrset.Weight != nil},
		{policyLatency, rrset.Region != ""},
		{policyFailover, rrset.Failover != ""},
		{policyGeolocation, rrset.GeoLocation != nil},
		{policyGeoproximity, rrset.GeoProximityLocation != nil},
		{policyIPBased, rrset.CidrRoutingConfig != nil},
		{policyAZAffinity, rrset.AZAffinity != nil},
		{policyMultivalue, rrset.MultiValueAnswer != nil && *rrset.MultiValueAnswer},
	} {
		if policy.named {
			policies = append(policies, policy.name)
		}
	}

	return policies
}

// checkRouting returns the error for a record set whose routing policy, set
// identifier and type do not fit together.
func checkRouting(rrset *ResourceRecordSet) error {
	policies := routingPolicies(rrset)

	switch {
	case len(policies) > 1:
		return invalidInput("Only one routing policy can be specified: %v", policies)
	case len(policies) == 0 && rrset.SetIdentifier != "":
		return invalidInput("SetIdentifier %s needs a routing policy", rrset.SetIdentifier)
	case len(policies) == 0:
		return nil
	case rrset.SetIdentifier == "":
		return invalidInput("Missing field SetIdentifier for %s with %s", rrset.Name, policies[0])
	case slices.Contains(unroutedTypes, rrset.Type),
		policies[0] == policyMultivalue && rrset.Type == "CNAME":
		return invalidInput("%s is not a valid type with %s", rrset.Type, policies[0])
	case policies[0] == policyMultivalue && rrset.AliasTarget != nil:
		return invalidInput("Multivalue answer records cannot be alias records")
	}

	return nil
}

// routingValue returns what a record set answers for, when no other record set
// of its name and type may answer for the same, and "" otherwise.
func routingValue(rrset *ResourceRecordSet) string {
	switch {
	case rrset.Region != "":
		return rrset.Region
	case rrset.Failover != "":
		return rrset.Failover
	case rrset.GeoLocation != nil:
		location := rrset.GeoLocation

		return location.ContinentCode + "/" + location.CountryCode + "/" + location.SubdivisionCode
	}

	return ""
}

// checkRecordSetGroup returns the error for the record sets of the name and
// type of rrset that cannot stand together: they share one routing policy, and
// each answers for something of its own.
func checkRecordSetGroup(records []ResourceRecordSet, rrset *ResourceRecordSet) error {
	var group []*ResourceRecordSet

	for i := range records {
		if records[i].Type == rrset.Type && equalsNormalizedDNSName(records[i].Name, rrset.Name) {
			group = append(group, &records[i])
		}
	}

	limit := maxRoutedSets
	if rrset.GeoProximityLocation != nil {
		limit = maxGeoproximitySets
	}

	if len(group) > limit {
		return invalidChange("RRSet with DNS name %s and type %s cannot have more than %d record sets", rrset.Name, rrset.Type, limit)
	}

	values := make(map[string]bool, len(group))

	for _, other := range group {
		if !slices.Equal(routingPolicies(other), routingPolicies(group[0])) {
			return invalidChange("RRSet with DNS name %s and type %s is not permitted: record sets of a name and type share one routing policy",
				rrset.Name, rrset.Type)
		}

		value := routingValue(other)
		if values[value] {
			return invalidChange("RRSet with DNS name %s and type %s already answers for %s", rrset.Name, rrset.Type, value)
		}

		values[value] = value != ""
	}

	return nil
}
