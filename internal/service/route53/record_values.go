package route53

import (
	"cmp"
	"reflect"
	"slices"
)

// hasValuesOf reports whether rrset, a record set as a DELETE names it, has the
// values of stored, the record set it identifies. Route 53 deletes only a
// record set with "the specified values". The order of the values does not
// matter, nor how the alias target's name is spelled.
func hasValuesOf(rrset, stored *ResourceRecordSet) bool {
	return reflect.DeepEqual(comparableValues(rrset), comparableValues(stored))
}

// comparableValues returns a copy of the record set in the form hasValuesOf
// compares: without its name, which may be spelled either way, and with one
// form for everything that can be written in two.
func comparableValues(rrset *ResourceRecordSet) ResourceRecordSet {
	values := *rrset
	values.Name = ""

	values.ResourceRecords = slices.SortedFunc(slices.Values(rrset.ResourceRecords), func(a, b ResourceRecord) int {
		return cmp.Compare(a.Value, b.Value)
	})

	if rrset.AliasTarget != nil {
		alias := *rrset.AliasTarget
		alias.DNSName = normalizeDNSName(alias.DNSName)
		values.AliasTarget = &alias
	}

	if rrset.MultiValueAnswer != nil && !*rrset.MultiValueAnswer {
		values.MultiValueAnswer = nil
	}

	if rrset.GeoProximityLocation != nil {
		location := *rrset.GeoProximityLocation
		if location.Bias != nil && *location.Bias == 0 {
			location.Bias = nil
		}

		values.GeoProximityLocation = &location
	}

	return values
}
