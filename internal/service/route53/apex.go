package route53

import "errors"

// The errors of a change batch that would leave a zone without its own NS or
// SOA record.
var (
	ErrApexNSRequired  = errors.New("the zone needs its own NS record")
	ErrApexSOARequired = errors.New("the zone needs its own SOA record")
)

// The types of the records every zone has at its name, and the TTLs Route 53
// gives them.
const (
	typeNS  = "NS"
	typeSOA = "SOA"

	apexNSTTL  = 172800
	apexSOATTL = 900
)

// hasRecord reports whether records hold one of the zone's own type.
func hasRecord(records []ResourceRecordSet, zoneName, recordType string) bool {
	return findRecordIndex(records, normalizeDNSName(zoneName), recordType) >= 0
}

// lostApexRecord returns the error for a change of a zone's records that drops
// its own NS or SOA record, or nil.
func lostApexRecord(zoneName string, before, after []ResourceRecordSet) error {
	if hasRecord(before, zoneName, typeNS) && !hasRecord(after, zoneName, typeNS) {
		return ErrApexNSRequired
	}

	if hasRecord(before, zoneName, typeSOA) && !hasRecord(after, zoneName, typeSOA) {
		return ErrApexSOARequired
	}

	return nil
}

// isApexRecord reports whether a record set is the zone's own NS or SOA record.
func isApexRecord(rrset *ResourceRecordSet, zoneName string) bool {
	return (rrset.Type == typeNS || rrset.Type == typeSOA) && equalsNormalizedDNSName(rrset.Name, normalizeDNSName(zoneName))
}

// restoreApexRecordsLocked gives the zones of a data directory written before
// zones had NS and SOA records the ones they lack. The caller must hold the
// lock.
func (s *MemoryStorage) restoreApexRecordsLocked() {
	for id, zone := range s.HostedZones {
		records := s.RecordSets[id]

		apex := apexRecords(normalizeDNSName(zone.Name))
		for i := range apex {
			if !hasRecord(records, zone.Name, apex[i].Type) {
				records = append(records, apex[i])
			}
		}

		s.RecordSets[id] = records
		zone.ResourceRecordSetCount = int64(len(records))
	}
}

// apexRecords returns the NS and SOA records of a zone of the name, which name
// the name servers kumo reports for a zone.
func apexRecords(name string) []ResourceRecordSet {
	servers := defaultDelegationSet().NameServers
	ns := make([]ResourceRecord, len(servers))

	for i, server := range servers {
		ns[i] = ResourceRecord{Value: server + "."}
	}

	soa := servers[0] + ". hostmaster.kumo.local. 1 7200 900 1209600 86400"

	return []ResourceRecordSet{
		{Name: name, Type: typeNS, TTL: new(int64(apexNSTTL)), ResourceRecords: ns},
		{Name: name, Type: typeSOA, TTL: new(int64(apexSOATTL)), ResourceRecords: []ResourceRecord{{Value: soa}}},
	}
}
