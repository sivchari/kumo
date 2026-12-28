package route53

// The types of the records every zone has at its name, and the TTLs Route 53
// gives them.
const (
	typeNS  = "NS"
	typeSOA = "SOA"

	apexNSTTL  = 172800
	apexSOATTL = 900
)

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
