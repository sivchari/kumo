package ec2

import (
	"fmt"
	"strconv"

	"github.com/sivchari/kumo/internal/service"
)

const subnetARNFormat = "arn:aws:ec2:%s:%s:subnet/%s"

// subnetFilters returns the DescribeSubnets filters for the subnets of the
// region. A subnet of kumo is never the default of its zone and has no IPv6
// block, Outpost or customer owned address pool.
func subnetFilters(region string) filterTable[*Subnet] {
	zone := func(s *Subnet) []string { return []string{s.AvailabilityZone} }
	zoneID := func(s *Subnet) []string { return zoneIDValues(s.AvailabilityZone) }
	cidr := func(s *Subnet) []string { return []string{s.CidrBlock} }
	never := fixedValue[*Subnet](valueFalse)

	return filterTable[*Subnet]{
		held: map[string]func(*Subnet) []string{
			// The camel case names are the spellings of older API references,
			// which AWS and the Terraform provider still use.
			filterNameAvailabilityZone:   zone,
			"availabilityZone":           zone,
			filterNameAvailabilityZoneID: zoneID,
			"availabilityZoneId":         zoneID,
			"cidr-block":                 cidr,
			"cidrBlock":                  cidr,
			filterNameCIDR:               cidr,
			"default-for-az":             never,
			"defaultForAz":               never,
			"available-ip-address-count": func(s *Subnet) []string {
				return []string{strconv.Itoa(s.AvailableIPAddressCount)}
			},
			"enable-dns64":                    never,
			"ipv6-native":                     never,
			"map-customer-owned-ip-on-launch": never,
			"map-public-ip-on-launch": func(s *Subnet) []string {
				return []string{boolString(s.MapPublicIPOnLaunch)}
			},
			filterNameOwnerID: accountValues[*Subnet],
			"private-dns-name-options-on-launch.hostname-type":                        fixedValue[*Subnet](hostnameTypeIPName),
			"private-dns-name-options-on-launch.enable-resource-name-dns-a-record":    never,
			"private-dns-name-options-on-launch.enable-resource-name-dns-aaaa-record": never,
			filterNameState: func(s *Subnet) []string { return []string{s.State} },
			"subnet-arn": func(s *Subnet) []string {
				return []string{fmt.Sprintf(subnetARNFormat, region, service.AccountID(), s.SubnetID)}
			},
			filterNameSubnetID: func(s *Subnet) []string { return []string{s.SubnetID} },
			filterNameVPCID:    func(s *Subnet) []string { return []string{s.VpcID} },
		},
		unheld: []string{
			"customer-owned-ipv4-pool",
			"enable-lni-at-device-index",
			"ipv6-cidr-block-association.association-id",
			"ipv6-cidr-block-association.ipv6-cidr-block",
			"ipv6-cidr-block-association.state",
			"outpost-arn",
		},
		tags: func(s *Subnet) []Tag { return s.Tags },
	}
}
