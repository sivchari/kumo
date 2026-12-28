package route53

import (
	"bytes"
	"errors"
	"slices"
	"testing"
)

const (
	apexZoneID   = "/hostedzone/ZAPEX"
	apexZoneName = "apex.example."
)

// apexStorage returns a storage holding one public zone.
func apexStorage(t *testing.T) *MemoryStorage {
	t.Helper()

	s := NewMemoryStorage()
	if err := s.CreateHostedZone(&HostedZone{ID: apexZoneID, Name: apexZoneName}); err != nil {
		t.Fatal(err)
	}

	return s
}

// change builds one change of a record set of the name and type.
func change(action, name, recordType string) Change {
	return Change{Action: action, ResourceRecordSet: ResourceRecordSet{
		Name:            name,
		Type:            recordType,
		TTL:             new(int64(60)),
		ResourceRecords: []ResourceRecord{{Value: "x."}},
	}}
}

// zoneRecords returns "name type" for every record set of the zone, and checks
// the zone's count of them.
func zoneRecords(t *testing.T, s *MemoryStorage, zoneID string) []string {
	t.Helper()

	records, err := s.GetRecordSets(zoneID)
	if err != nil {
		t.Fatal(err)
	}

	zone, err := s.GetHostedZone(zoneID)
	if err != nil {
		t.Fatal(err)
	}

	if zone.ResourceRecordSetCount != int64(len(records)) {
		t.Errorf("ResourceRecordSetCount = %d, want %d", zone.ResourceRecordSetCount, len(records))
	}

	keys := make([]string, 0, len(records))
	for i := range records {
		keys = append(keys, records[i].Name+" "+records[i].Type)
	}

	slices.Sort(keys)

	return keys
}

// The Terraform AWS provider takes a private zone's name servers from its NS
// record, and fails without one. Every zone has one.
func TestCreateHostedZone_ApexRecords(t *testing.T) {
	t.Parallel()

	want := []string{apexZoneName + " NS", apexZoneName + " SOA"}
	if got := zoneRecords(t, apexStorage(t), apexZoneID); !slices.Equal(got, want) {
		t.Errorf("records = %v, want %v", got, want)
	}
}

func TestChangeRecordSets_ApexRecordsStay(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		changes []Change
		want    error
	}{
		"delete NS":       {[]Change{change("DELETE", apexZoneName, typeNS)}, ErrApexNSRequired},
		"delete SOA":      {[]Change{change("DELETE", "APEX.example", typeSOA)}, ErrApexSOARequired},
		"replace NS":      {[]Change{change("DELETE", apexZoneName, typeNS), change("CREATE", apexZoneName, typeNS)}, nil},
		"upsert SOA":      {[]Change{change("UPSERT", apexZoneName, typeSOA)}, nil},
		"create NS again": {[]Change{change("CREATE", apexZoneName, typeNS)}, ErrRecordSetAlreadyExists},
		"delegation": {[]Change{
			change("CREATE", "sub."+apexZoneName, typeNS),
			change("DELETE", "sub."+apexZoneName, typeNS),
		}, nil},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			s := apexStorage(t)
			if err := s.ChangeRecordSets(apexZoneID, tt.changes); !errors.Is(err, tt.want) {
				t.Errorf("ChangeRecordSets = %v, want %v", err, tt.want)
			}

			if got := zoneRecords(t, s, apexZoneID); len(got) != 2 {
				t.Errorf("records = %v, want the apex NS and SOA", got)
			}
		})
	}
}

// Only the zone's own NS and SOA records leave it empty: a delegation does not.
func TestDeleteHostedZone_Delegation(t *testing.T) {
	t.Parallel()

	s := apexStorage(t)
	if err := s.ChangeRecordSets(apexZoneID, []Change{change("CREATE", "sub."+apexZoneName, typeNS)}); err != nil {
		t.Fatal(err)
	}

	if err := s.DeleteHostedZone(apexZoneID); !errors.Is(err, ErrHostedZoneNotEmpty) {
		t.Fatalf("DeleteHostedZone = %v, want %v", err, ErrHostedZoneNotEmpty)
	}

	if err := s.ChangeRecordSets(apexZoneID, []Change{change("DELETE", "sub."+apexZoneName, typeNS)}); err != nil {
		t.Fatal(err)
	}

	if err := s.DeleteHostedZone(apexZoneID); err != nil {
		t.Errorf("DeleteHostedZone with only the apex records: %v", err)
	}
}

// Loading a state saved by this version changes nothing.
func TestLoad_SavedStateIsKept(t *testing.T) {
	t.Parallel()

	s := apexStorage(t)
	if err := s.ChangeRecordSets(apexZoneID, []Change{
		change("UPSERT", apexZoneName, typeNS),
		change("CREATE", "www."+apexZoneName, "A"),
	}); err != nil {
		t.Fatal(err)
	}

	saved, err := s.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}

	loaded := NewMemoryStorage()
	if err := loaded.UnmarshalJSON(saved); err != nil {
		t.Fatal(err)
	}

	again, err := loaded.MarshalJSON()
	if err != nil || !bytes.Equal(again, saved) {
		t.Errorf("loading changed the state (%v)\nsaved:  %s\nloaded: %s", err, saved, again)
	}
}

// Data directories written before zones had these records get them when
// loaded, without losing the ones a user stored.
func TestLoad_ApexRecords(t *testing.T) {
	t.Parallel()

	ns := change("UPSERT", testZoneName, typeNS).ResourceRecordSet
	s := loadSnapshot(t, []ResourceRecordSet{ns})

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
