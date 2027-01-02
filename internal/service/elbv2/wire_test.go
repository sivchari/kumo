package elbv2

import (
	"net/url"
	"testing"
	"time"
)

// One request names a member by its number, which must not size an allocation.
func TestMemberList_HugeMemberNumber(t *testing.T) {
	t.Parallel()

	form := url.Values{"Targets.member.1000000.Id": {"i-1"}, "Targets.member.2.Id": {"i-2"}}

	members := memberList(form, "Targets")
	if len(members) != 2 || members[0].Get("Id") != "i-2" || members[1].Get("Id") != "i-1" {
		t.Errorf("members = %v, want i-2 then i-1", members)
	}
}

// The wire format ends in Z, so a server outside UTC has to convert. CI runs in
// UTC, where the integration tests cannot tell.
func TestConvertToXMLLoadBalancer_CreatedTimeInUTC(t *testing.T) {
	t.Parallel()

	created := time.Date(2026, time.March, 1, 9, 30, 0, 0, time.FixedZone("JST", 9*60*60))

	got := convertToXMLLoadBalancer(&LoadBalancer{CreatedTime: created}).CreatedTime
	if want := "2026-03-01T00:30:00.000Z"; got != want {
		t.Errorf("CreatedTime = %s, want %s", got, want)
	}
}
