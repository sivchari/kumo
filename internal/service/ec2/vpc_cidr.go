package ec2

import (
	"fmt"
	"net/netip"
)

// The netmask lengths AWS allows for the IPv4 block of a VPC or a subnet.
const (
	minBlockNetmask = 16
	maxBlockNetmask = 28
)

// The codes AWS answers for a block of a size it does not allow. The EC2 error
// list spells the VPC one InvalidVpcRange, but the service sends the dotted
// form.
const (
	errCodeInvalidVpcRange    = "InvalidVpc.Range"
	errCodeInvalidSubnetRange = "InvalidSubnet.Range"
)

// canonicalBlock returns the IPv4 block of a new VPC or subnet without its host
// bits, which is how AWS stores it. rangeCode is the error code for a block of a
// size AWS does not allow.
func canonicalBlock(cidr, rangeCode string) (netip.Prefix, error) {
	prefix, err := netip.ParsePrefix(cidr)
	if err != nil || !prefix.Addr().Is4() {
		return netip.Prefix{}, &Error{
			Code:    errInvalidParameter,
			Message: fmt.Sprintf("Value (%s) for parameter cidrBlock is invalid. This is not a valid CIDR block.", cidr),
		}
	}

	if prefix.Bits() < minBlockNetmask || prefix.Bits() > maxBlockNetmask {
		return netip.Prefix{}, &Error{Code: rangeCode, Message: fmt.Sprintf("The CIDR '%s' is invalid.", cidr)}
	}

	return prefix.Masked(), nil
}
