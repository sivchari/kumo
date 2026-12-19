package ec2

import (
	"errors"
	"strings"
	"testing"
)

const fragMissingPorts = "Must specify both from and to ports"

type canonicalPortsCase struct {
	name         string
	protocol     string
	from, to     int
	omitFrom     bool
	omitTo       bool
	wantFrom     int
	wantTo       int
	wantErrCode  string
	wantErrFrags string
}

var canonicalPortsAccepted = []canonicalPortsCase{
	{name: "tcp range", protocol: ipProtocolTCP, from: 80, to: 443, wantFrom: 80, wantTo: 443},
	{name: "tcp single port", protocol: ipProtocolTCP, from: 22, to: 22, wantFrom: 22, wantTo: 22},
	{name: "tcp port zero", protocol: ipProtocolTCP, from: 0, to: 0, wantFrom: 0, wantTo: 0},
	{name: "tcp highest port", protocol: ipProtocolUDP, from: 65535, to: 65535, wantFrom: 65535, wantTo: 65535},
	{name: "tcp all ports", protocol: ipProtocolTCP, from: -1, to: -1, wantFrom: -1, wantTo: -1},
	{name: "all protocols ignore ports", protocol: protocolAll, from: 5, to: 1, wantFrom: -1, wantTo: -1},
	{name: "all protocols without ports", protocol: protocolAll, omitFrom: true, omitTo: true, wantFrom: -1, wantTo: -1},
	{name: "icmp type and code", protocol: ipProtocolICMP, from: 8, to: 0, wantFrom: 8, wantTo: 0},
	{name: "icmp code above type", protocol: ipProtocolICMP, from: 3, to: 13, wantFrom: 3, wantTo: 13},
	{name: "icmp all types", protocol: ipProtocolICMP, from: -1, to: -1, wantFrom: -1, wantTo: -1},
	{name: "icmp all codes of a type", protocol: ipProtocolICMP, from: 8, to: -1, wantFrom: 8, wantTo: -1},
	{name: "icmpv6 optional ports", protocol: ipProtocolICMPv6, omitFrom: true, omitTo: true, wantFrom: -1, wantTo: -1},
	{name: "protocol number without ports", protocol: "47", omitFrom: true, omitTo: true, wantFrom: -1, wantTo: -1},
}

var canonicalPortsRejected = []canonicalPortsCase{
	{
		name: "tcp without ports", protocol: ipProtocolTCP, omitFrom: true, omitTo: true,
		wantErrCode: errInvalidParameter, wantErrFrags: fragMissingPorts,
	},
	{
		name: "udp without toPort", protocol: ipProtocolUDP, from: 53, omitTo: true,
		wantErrCode: errInvalidParameter, wantErrFrags: fragMissingPorts,
	},
	{
		name: "icmp without ports", protocol: ipProtocolICMP, omitFrom: true, omitTo: true,
		wantErrCode: errInvalidParameter, wantErrFrags: fragMissingPorts,
	},
	{
		name: "icmpv6 with one end", protocol: ipProtocolICMPv6, from: 128, omitTo: true,
		wantErrCode: errCodeInvalidPermissionMalformed, wantErrFrags: "together or not at all",
	},
	{
		name: "from above to", protocol: ipProtocolTCP, from: 443, to: 80,
		wantErrCode: errInvalidParameter, wantErrFrags: "Invalid TCP/UDP port range(443:80)",
	},
	{
		name: "only from is all ports", protocol: ipProtocolTCP, from: -1, to: 80,
		wantErrCode: errInvalidParameter, wantErrFrags: "Invalid TCP/UDP port range(-1:80)",
	},
	{
		name: "only to is all ports", protocol: ipProtocolTCP, from: 80, to: -1,
		wantErrCode: errInvalidParameter, wantErrFrags: "Invalid TCP/UDP port range(80:-1)",
	},
	{
		name: "from above 65535", protocol: ipProtocolTCP, from: 65536, to: 65536,
		wantErrCode: errInvalidParameter, wantErrFrags: "TCP/UDP (from) port (65536) out of range",
	},
	{
		name: "to above 65535", protocol: ipProtocolTCP, from: 1, to: 70000,
		wantErrCode: errInvalidParameter, wantErrFrags: "TCP/UDP (to) port (70000) out of range",
	},
	{
		name: "below -1", protocol: ipProtocolUDP, from: -2, to: 10,
		wantErrCode: errInvalidParameter, wantErrFrags: "TCP/UDP (from) port (-2) out of range",
	},
	{
		name: "icmp type above 255", protocol: ipProtocolICMP, from: 256, to: 0,
		wantErrCode: errInvalidParameter, wantErrFrags: "TCP/UDP (from) port (256) out of range",
	},
	{
		name: "icmp all types needs all codes", protocol: ipProtocolICMP, from: -1, to: 0,
		wantErrCode: errCodeInvalidPermissionMalformed, wantErrFrags: "all ICMP types",
	},
}

func TestCanonicalPorts(t *testing.T) {
	t.Parallel()

	for _, tt := range canonicalPortsAccepted {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			from, to, err := canonicalPorts(tt.protocol, tt.from, tt.to, tt.omitFrom, tt.omitTo)
			if err != nil || from != tt.wantFrom || to != tt.wantTo {
				t.Errorf("canonicalPorts = %d, %d, %v; want %d, %d", from, to, err, tt.wantFrom, tt.wantTo)
			}
		})
	}
}

func TestCanonicalPorts_Rejections(t *testing.T) {
	t.Parallel()

	for _, tt := range canonicalPortsRejected {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, _, err := canonicalPorts(tt.protocol, tt.from, tt.to, tt.omitFrom, tt.omitTo)

			var ec2Err *Error
			if !errors.As(err, &ec2Err) || ec2Err.Code != tt.wantErrCode || !strings.Contains(ec2Err.Message, tt.wantErrFrags) {
				t.Fatalf("error = %v, want code %s containing %q", err, tt.wantErrCode, tt.wantErrFrags)
			}
		})
	}
}

func TestValidateProtocol(t *testing.T) {
	t.Parallel()

	for _, ok := range []string{protocolAll, ipProtocolTCP, ipProtocolUDP, ipProtocolICMP, ipProtocolICMPv6, "0", "47", "255"} {
		if err := validateProtocol(ok); err != nil {
			t.Errorf("validateProtocol(%q) = %v", ok, err)
		}
	}

	for _, bad := range []string{"256", "-2", "http", "tcpx"} {
		var ec2Err *Error
		if err := validateProtocol(bad); !errors.As(err, &ec2Err) || ec2Err.Code != errInvalidParameter {
			t.Errorf("validateProtocol(%q) = %v, want InvalidParameterValue", bad, err)
		}
	}
}

func TestPermissionsFromForm_Ports(t *testing.T) {
	t.Parallel()

	form := map[string][]string{
		formKeyIPProtocol1:           {protocolTCP},
		formKeyFromPort1:             {"22"},
		formKeyIPProtocol2:           {protocolTCP},
		"IpPermissions.3.IpProtocol": {protocolTCP},
		"IpPermissions.3.FromPort":   {descSSH},
		"IpPermissions.3.ToPort":     {"22"},
	}

	perms := parseIPPermissionsFromForm(form)
	if len(perms) != 3 {
		t.Fatalf("len(perms) = %d, want 3", len(perms))
	}

	if perms[0].FromPort != 22 || perms[0].omitFromPort || !perms[0].omitToPort {
		t.Errorf("perms[0] = %+v, want fromPort 22 given and toPort omitted", perms[0])
	}

	if !perms[1].omitFromPort || !perms[1].omitToPort {
		t.Errorf("perms[1] = %+v, want both ports omitted", perms[1])
	}

	if perms[2].portErr == nil {
		t.Error("an unparsable port was read as 0")
	}

	for i := range perms {
		var ec2Err *Error
		if _, err := normalizePermission(&perms[i]); !errors.As(err, &ec2Err) || ec2Err.Code != errInvalidParameter {
			t.Errorf("normalizePermission(perms[%d]) = %v, want InvalidParameterValue", i, err)
		}
	}
}

func TestPermissionsFromForm_FlatPorts(t *testing.T) {
	t.Parallel()

	perms, err := permissionsFromForm(map[string][]string{formKeyFlatIPProtocol: {protocolTCP}, formKeyFlatCidrIP: {cidrTenSlash8}, "FromPort": {"x"}, "ToPort": {"22"}})
	if err != nil || len(perms) != 1 || perms[0].portErr == nil {
		t.Fatalf("flat form with an unparsable port = %+v, %v", perms, err)
	}

	perms, err = permissionsFromForm(map[string][]string{formKeyFlatIPProtocol: {protocolTCP}, formKeyFlatCidrIP: {cidrTenSlash8}})
	if err != nil || len(perms) != 1 || !perms[0].omitFromPort || !perms[0].omitToPort {
		t.Fatalf("flat form without ports = %+v, %v", perms, err)
	}
}

func TestAuthorizeSecurityGroupRules_PortValidation(t *testing.T) {
	t.Parallel()

	store, web, _ := newRuleTestStore(t)
	cidr := []IPRange{{CidrIP: cidrTenSlash8}}

	tests := map[string]IPPermission{
		"reversed range": {IPProtocol: protocolTCP, FromPort: 443, ToPort: 80, IPRanges: cidr},
		"port too high":  {IPProtocol: protocolTCP, FromPort: 1, ToPort: 65536, IPRanges: cidr},
		"unknown proto":  {IPProtocol: "bogus", FromPort: 1, ToPort: 2, IPRanges: cidr},
		"missing ports":  {IPProtocol: protocolTCP, omitFromPort: true, omitToPort: true, IPRanges: cidr},
	}

	for name, perm := range tests {
		_, err := store.AuthorizeSecurityGroupRules(t.Context(), web.GroupID, "", false, []IPPermission{perm}, nil)

		var ec2Err *Error
		if !errors.As(err, &ec2Err) || ec2Err.Code != errInvalidParameter {
			t.Errorf("%s: error = %v, want InvalidParameterValue", name, err)
		}
	}

	rules, err := store.AuthorizeSecurityGroupRules(t.Context(), web.GroupID, "", false, []IPPermission{
		{IPProtocol: ipProtocolICMP, FromPort: -1, ToPort: -1, IPRanges: cidr},
		{IPProtocol: ipProtocolICMPv6, omitFromPort: true, omitToPort: true, IPv6Ranges: []IPv6Range{{CidrIPv6: cidrIPv6Doc}}},
	}, nil)
	if err != nil || len(rules) != 2 || rules[0].FromPort != -1 || rules[1].FromPort != -1 || rules[1].ToPort != -1 {
		t.Errorf("icmp rules = %+v, %v", rules, err)
	}
}
