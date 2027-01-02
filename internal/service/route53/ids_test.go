package route53

import (
	"bytes"
	"errors"
	"math"
	"testing"
)

// drawID must skip every byte at or above idRejectThreshold: kept, 252-255
// would map to A-D and make those characters more likely than the others.
// The source starts with more bytes to skip than one read takes, then mixes
// bytes to skip with bytes to keep, so the expected ID is exact.
func TestDrawID_SkipsBytesAtOrAboveRejectThreshold(t *testing.T) {
	t.Parallel()

	var skipped []byte
	for b := byte(math.MaxUint8); int(b) >= idRejectThreshold; b-- {
		skipped = append(skipped, b)
	}

	src := bytes.Repeat(skipped, idRandomLength)
	// The largest byte below the threshold maps to the last character, '9'.
	src = append(src, byte(idRejectThreshold-1))
	// 0-11 map to 'A'-'L', each one after a byte to skip.
	for b := range byte(idRandomLength - 1) {
		src = append(src, skipped[int(b)%len(skipped)], b)
	}

	fill := func(buf []byte) {
		if len(src) == 0 {
			t.Fatal("drawID read past the end of the test source")
		}

		n := copy(buf, src)
		src = src[n:]

		// Pad a short last read with a byte drawID must skip.
		for i := n; i < len(buf); i++ {
			buf[i] = math.MaxUint8
		}
	}

	const want = "Z9ABCDEFGHIJKL"
	if got := drawID('Z', fill); got != want {
		t.Errorf("drawID = %q, want %q", got, want)
	}
}

// idSequence returns an ID generator that yields ids in order and then repeats
// the last one.
func idSequence(ids ...string) func() string {
	return func() string {
		id := ids[0]

		if len(ids) > 1 {
			ids = ids[1:]
		}

		return id
	}
}

// A generated ID that is already taken neither fails the request nor touches
// what is stored under it, and a generator that only returns taken IDs ends in
// an error.
func TestInsert_TakenID(t *testing.T) {
	t.Parallel()

	const (
		existingName  = "existing.example."
		storedComment = "first"
	)

	store := NewMemoryStorage()
	newZone := func(name string) *HostedZone {
		return &HostedZone{Name: name, CallerReference: name}
	}

	if err := store.CreateHostedZone(&HostedZone{ID: "/hostedzone/ZTAKEN", Name: existingName, CallerReference: existingName}); err != nil {
		t.Fatal(err)
	}

	if err := store.PutChange(&ChangeInfo{ID: "/change/CTAKEN", Comment: storedComment}); err != nil {
		t.Fatal(err)
	}

	svc := New(store)
	svc.nextZoneID = idSequence("ZTAKEN", "ZFRESH")
	svc.nextChangeID = idSequence("CTAKEN", "CFRESH")

	zone := newZone("new.example.")
	if err := svc.insertHostedZone(zone); err != nil || zone.ID != "/hostedzone/ZFRESH" {
		t.Errorf("insertHostedZone: ID %q, error %v", zone.ID, err)
	}

	change, err := svc.recordInSyncChange("second")
	if err != nil || change.ID != "/change/CFRESH" {
		t.Errorf("recordInSyncChange: ID %q, error %v", change.ID, err)
	}

	if kept, err := store.GetHostedZone("/hostedzone/ZTAKEN"); err != nil || kept.Name != existingName {
		t.Errorf("zone under the taken ID = %+v, error %v", kept, err)
	}

	if kept, err := store.GetChange("CTAKEN"); err != nil || kept.Comment != storedComment {
		t.Errorf("change under the taken ID = %+v, error %v", kept, err)
	}

	svc.nextZoneID = idSequence("ZTAKEN")
	if err := svc.insertHostedZone(newZone("other.example.")); !errors.Is(err, errNoFreeID) {
		t.Errorf("insertHostedZone with only taken IDs: %v, want %v", err, errNoFreeID)
	}
}
