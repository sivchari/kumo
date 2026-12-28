package route53

import (
	"slices"
	"testing"
)

// Data directories written before zones had these records get them when
// loaded, without losing the ones a user stored.
func TestLoad_ApexRecords(t *testing.T) {
	t.Parallel()

	s := loadSnapshot(t, []ResourceRecordSet{{
		Name: testZoneName, Type: typeNS, ResourceRecords: []ResourceRecord{{Value: "x."}},
	}})

	records, err := s.GetRecordSets(testZoneID)
	if err != nil {
		t.Fatal(err)
	}

	types := make([]string, 0, len(records))
	for i := range records {
		types = append(types, records[i].Type+" "+records[i].ResourceRecords[0].Value)
	}

	want := []string{"NS x.", "SOA ns-1.kumo.local. hostmaster.kumo.local. 1 7200 900 1209600 86400"}
	if !slices.Equal(types, want) {
		t.Errorf("records = %q, want %q", types, want)
	}

	zone, err := s.GetHostedZone(testZoneID)
	if err != nil || zone.ResourceRecordSetCount != 2 {
		t.Errorf("zone = %+v (%v), want a count of 2", zone, err)
	}
}
