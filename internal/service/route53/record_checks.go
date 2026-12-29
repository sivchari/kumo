package route53

import (
	"net/netip"
	"slices"
	"strings"
	"unicode/utf8"
)

// The limits of a ChangeResourceRecordSets request and of the record sets of a
// zone, from the "Quotas" page of the Developer Guide.
const (
	maxRequestRecords     = 1000
	maxRequestValueChars  = 32000
	maxRecordsPerSet      = 400
	maxRoutedSets         = 100
	maxGeoproximitySets   = 30
	upsertCountMultiplier = 2
)

// typeCNAME is the type of a record that no other type shares its name with.
const typeCNAME = "CNAME"

// checkRequestSize returns the error for a change batch over the limits of one
// request. An alias record counts as a record, and Route 53 counts what an
// UPSERT holds twice.
func checkRequestSize(changes []Change) error {
	var records, chars int

	for i := range changes {
		rrset := &changes[i].ResourceRecordSet
		count, length := len(rrset.ResourceRecords), 0

		if rrset.AliasTarget != nil {
			count++
		}

		for _, record := range rrset.ResourceRecords {
			length += utf8.RuneCountInString(record.Value)
		}

		if changes[i].Action == actionUpsert {
			count, length = count*upsertCountMultiplier, length*upsertCountMultiplier
		}

		records, chars = records+count, chars+length
	}

	switch {
	case records > maxRequestRecords:
		return invalidChange("A request cannot contain more than %d ResourceRecord elements", maxRequestRecords)
	case chars > maxRequestValueChars:
		return invalidChange("The Value elements of a request cannot exceed %d characters", maxRequestValueChars)
	}

	return nil
}

// checkRecordSet returns the error for a record set that the zone of the name
// cannot hold, whatever else it holds. rrset's name is normalized.
func checkRecordSet(zoneName string, rrset *ResourceRecordSet) error {
	if !strings.HasPrefix(reversedLabelsKey(rrset.Name), reversedLabelsKey(zoneName)) {
		return invalidChange("RRSet with DNS name %s is not permitted in zone %s", rrset.Name, zoneName)
	}

	if rrset.Type == typeCNAME && equalsNormalizedDNSName(zoneName, rrset.Name) {
		return invalidChange("RRSet of type CNAME with DNS name %s is not permitted at apex in zone %s", rrset.Name, zoneName)
	}

	if err := checkRecordFields(rrset); err != nil {
		return err
	}

	if err := checkRouting(rrset); err != nil {
		return err
	}

	return checkRecordValues(rrset)
}

// checkRecordFields returns the error for a record set that has neither an
// alias target nor both a TTL and values, or has both.
func checkRecordFields(rrset *ResourceRecordSet) error {
	alias := rrset.AliasTarget != nil
	hasTTL, hasValues := rrset.TTL != nil, len(rrset.ResourceRecords) > 0

	if (alias && !hasTTL && !hasValues) || (!alias && hasTTL && hasValues) {
		return nil
	}

	return invalidInput("Expected exactly one of [AliasTarget, all of [TTL, and ResourceRecords]] for %s", rrset.Name)
}

// checkRecordValues returns the error for more values than a record set holds,
// or for an address record with a value that is not an address of its family.
func checkRecordValues(rrset *ResourceRecordSet) error {
	if len(rrset.ResourceRecords) > maxRecordsPerSet {
		return invalidChange("A record set cannot hold more than %d values", maxRecordsPerSet)
	}

	if rrset.Type != "A" && rrset.Type != "AAAA" {
		return nil
	}

	for _, record := range rrset.ResourceRecords {
		address, err := netip.ParseAddr(record.Value)
		if err != nil || address.Zone() != "" || address.Is4() != (rrset.Type == "A") {
			return invalidChange("Invalid Resource Record: %q is not a valid value of type %s", record.Value, rrset.Type)
		}
	}

	return nil
}

// checkCNAME returns the error for a name that has a CNAME record set and a
// record set of another type: "if you create a CNAME record for a subdomain,
// you cannot create any other records for that subdomain".
func checkCNAME(records []ResourceRecordSet, name string) error {
	named := slices.DeleteFunc(slices.Clone(records), func(rrset ResourceRecordSet) bool {
		return !equalsNormalizedDNSName(rrset.Name, name)
	})

	isCNAME := func(rrset ResourceRecordSet) bool { return rrset.Type == typeCNAME }
	other := func(rrset ResourceRecordSet) bool { return !isCNAME(rrset) }

	if slices.ContainsFunc(named, isCNAME) && slices.ContainsFunc(named, other) {
		return invalidChange("RRSet of type CNAME with DNS name %s is not permitted as it conflicts with other records with the same DNS name", name)
	}

	return nil
}
