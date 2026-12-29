package route53

import "testing"

// What storage keeps is its own: writing to what was given to it, or to what it
// returned, changes nothing.
func TestMemoryStorage_KeepsItsOwnCopies(t *testing.T) {
	t.Parallel()

	const zoneID, zoneName = "/hostedzone/Z1", "copies.example."

	s := NewMemoryStorage()
	zone := &HostedZone{ID: zoneID, Name: zoneName}
	change := &ChangeInfo{ID: "/change/C1", Status: "INSYNC"}

	if err := s.CreateHostedZone(zone); err != nil {
		t.Fatal(err)
	}

	if err := s.PutChange(change); err != nil {
		t.Fatal(err)
	}

	zone.Name, change.Status = "given.example.", "PENDING"

	read := func() (string, string, string) {
		t.Helper()

		gotZone, zoneErr := s.GetHostedZone(zoneID)
		records, recordsErr := s.GetRecordSets(zoneID)
		gotChange, changeErr := s.GetChange("C1")

		if zoneErr != nil || recordsErr != nil || changeErr != nil {
			t.Fatal(zoneErr, recordsErr, changeErr)
		}

		name, recordName, status := gotZone.Name, records[0].Name, gotChange.Status
		gotZone.Name, records[0].Name, gotChange.Status = "returned.example.", "returned.example.", "PENDING"

		return name, recordName, status
	}

	for range 2 {
		if name, recordName, status := read(); name != zoneName || recordName != zoneName || status != "INSYNC" {
			t.Errorf("zone %q, record %q, change %q", name, recordName, status)
		}
	}
}
