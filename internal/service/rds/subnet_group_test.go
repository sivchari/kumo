package rds

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

const (
	testSubnetA = "subnet-a"
	testSubnetB = "subnet-b"
	testVpc1    = "vpc-1"
	testVpc2    = "vpc-2"
	testZoneA   = "us-east-1a"
	testZoneB   = "us-east-1b"
)

func TestValidateSubnetGroupSubnets_Valid(t *testing.T) {
	t.Parallel()

	infos := []SubnetInfo{
		{ID: testSubnetA, VpcID: testVpc1, AvailabilityZone: testZoneA},
		{ID: testSubnetB, VpcID: testVpc1, AvailabilityZone: testZoneB},
	}

	vpcID, subnets, err := validateSubnetGroupSubnets(infos)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if vpcID != testVpc1 {
		t.Errorf("vpcID = %q, want %q", vpcID, testVpc1)
	}

	want := []Subnet{
		{SubnetIdentifier: testSubnetA, SubnetAvailabilityZone: testZoneA, SubnetStatus: subnetStatusActive},
		{SubnetIdentifier: testSubnetB, SubnetAvailabilityZone: testZoneB, SubnetStatus: subnetStatusActive},
	}

	if !slices.Equal(subnets, want) {
		t.Errorf("subnets = %+v, want %+v", subnets, want)
	}
}

func TestValidateSubnetGroupSubnets_Invalid(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		infos    []SubnetInfo
		wantCode string
		wantMsg  string
	}{
		{
			name: "one AZ",
			infos: []SubnetInfo{
				{ID: testSubnetA, VpcID: testVpc1, AvailabilityZone: testZoneA},
				{ID: testSubnetB, VpcID: testVpc1, AvailabilityZone: testZoneA},
			},
			wantCode: errDBSubnetGroupDoesNotCoverAZs,
			wantMsg:  "Current AZ coverage: " + testZoneA,
		},
		{
			name:     "no subnets",
			wantCode: errDBSubnetGroupDoesNotCoverAZs,
		},
		{
			name: "different VPCs",
			infos: []SubnetInfo{
				{ID: testSubnetA, VpcID: testVpc1, AvailabilityZone: testZoneA},
				{ID: testSubnetB, VpcID: testVpc2, AvailabilityZone: testZoneB},
			},
			wantCode: errInvalidSubnet,
			wantMsg:  testVpc1 + ", " + testVpc2,
		},
		{
			name: "different VPCs are reported before AZ coverage",
			infos: []SubnetInfo{
				{ID: testSubnetA, VpcID: testVpc1, AvailabilityZone: testZoneA},
				{ID: testSubnetB, VpcID: testVpc2, AvailabilityZone: testZoneA},
			},
			wantCode: errInvalidSubnet,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, _, err := validateSubnetGroupSubnets(tt.infos)

			var rdsErr *Error
			if !errors.As(err, &rdsErr) {
				t.Fatalf("error = %v, want *Error", err)
			}

			if rdsErr.Code != tt.wantCode {
				t.Errorf("code = %q, want %q", rdsErr.Code, tt.wantCode)
			}

			if !strings.Contains(rdsErr.Message, tt.wantMsg) {
				t.Errorf("message = %q, want it to contain %q", rdsErr.Message, tt.wantMsg)
			}
		})
	}
}

func TestUniqueStrings(t *testing.T) {
	t.Parallel()

	got := uniqueStrings([]string{"b", "a", "b", "c", "a"})
	if want := []string{"b", "a", "c"}; !slices.Equal(got, want) {
		t.Errorf("uniqueStrings = %v, want %v", got, want)
	}
}
