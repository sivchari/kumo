package ec2

import (
	"fmt"
	"strconv"
	"strings"
)

// Protocol names a rule may use, as AWS stores them.
const (
	ipProtocolTCP    = "tcp"
	ipProtocolUDP    = "udp"
	ipProtocolICMP   = "icmp"
	ipProtocolICMPv6 = "icmpv6"
)

const (
	// maxPort is the highest TCP/UDP port. maxICMPType is the highest ICMP type
	// or code, which share FromPort and ToPort with ports.
	maxPort     = 65535
	maxICMPType = 255

	// maxProtocolNumber is the highest IANA protocol number a rule may name.
	maxProtocolNumber = 255

	errCodeInvalidPermissionMalformed = "InvalidPermission.Malformed"
)

// validateProtocol rejects a protocol that is neither all protocols, one of
// tcp, udp, icmp and icmpv6, nor a protocol number. protocol is already in
// the form normalizeProtocol returns.
func validateProtocol(protocol string) error {
	switch protocol {
	case protocolAll, ipProtocolTCP, ipProtocolUDP, ipProtocolICMP, ipProtocolICMPv6:
		return nil
	}

	if n, err := strconv.Atoi(protocol); err == nil && n >= 0 && n <= maxProtocolNumber {
		return nil
	}

	return &Error{
		Code:    errInvalidParameter,
		Message: fmt.Sprintf("Invalid value '%s' for IP protocol. Unknown protocol.", protocol),
	}
}

// protocolRequiresPorts reports whether a rule on the protocol must give a port
// range: "For tcp, udp, and icmp, you must specify a port range. For icmpv6,
// the port range is optional" (IpPermission IpProtocol, EC2 API reference).
func protocolRequiresPorts(protocol string) bool {
	return protocol == ipProtocolTCP || protocol == ipProtocolUDP || protocol == ipProtocolICMP
}

// canonicalPorts validates the port range of a rule on the normalized protocol
// and returns the range AWS stores. omitFrom and omitTo say the request left
// the member out.
//
// For the all-traffic protocol AWS ignores any range and reports -1 for both
// ends. A protocol that needs no range and got none is stored the same way. For
// ICMP the two members are a type and a code, each between 0 and 255 or -1; -1
// for the type requires -1 for the code. For every other protocol they are
// the ends of one range of ports (0-65535, or -1 for all) that must be in order.
func canonicalPorts(protocol string, from, to int, omitFrom, omitTo bool) (int, int, error) {
	if protocol == protocolAll {
		return allPorts, allPorts, nil
	}

	if (omitFrom || omitTo) && protocolRequiresPorts(protocol) {
		return 0, 0, &Error{
			Code:    errInvalidParameter,
			Message: "Invalid value 'null' for portRange. Must specify both from and to ports with TCP/UDP.",
		}
	}

	if omitFrom && omitTo {
		return allPorts, allPorts, nil
	}

	if omitFrom != omitTo {
		return 0, 0, &Error{
			Code:    errCodeInvalidPermissionMalformed,
			Message: "fromPort and toPort must be given together or not at all",
		}
	}

	highest := maxPort
	if protocol == ipProtocolICMP || protocol == ipProtocolICMPv6 {
		highest = maxICMPType
	}

	for _, bound := range []struct {
		name  string
		value int
	}{{"from", from}, {"to", to}} {
		if bound.value != allPorts && (bound.value < 0 || bound.value > highest) {
			return 0, 0, &Error{
				Code:    errInvalidParameter,
				Message: fmt.Sprintf("TCP/UDP (%s) port (%d) out of range", bound.name, bound.value),
			}
		}
	}

	return from, to, checkPortOrder(protocol, from, to)
}

// checkPortOrder rejects a from/to pair that is not a range on the protocol.
func checkPortOrder(protocol string, from, to int) error {
	if protocol == ipProtocolICMP || protocol == ipProtocolICMPv6 {
		if from == allPorts && to != allPorts {
			return &Error{
				Code:    errCodeInvalidPermissionMalformed,
				Message: "fromPort is -1 (all ICMP types), so toPort must be -1 (all ICMP codes) too",
			}
		}

		return nil
	}

	if (from == allPorts) != (to == allPorts) || from > to {
		return &Error{
			Code:    errInvalidParameter,
			Message: fmt.Sprintf("Invalid TCP/UDP port range(%d:%d)", from, to),
		}
	}

	return nil
}

// setPorts records the FromPort and ToPort members of a request on p. A member
// that was left out is remembered as omitted; one that is not an integer makes
// normalizePermission fail with the error AWS answers.
func (p *IPPermission) setPorts(fromValues, toValues []string) {
	var fromErr, toErr error

	p.FromPort, p.omitFromPort, fromErr = parsePortMember(fromValues, "fromPort")
	p.ToPort, p.omitToPort, toErr = parsePortMember(toValues, "toPort")

	if fromErr != nil {
		p.portErr = fromErr
	} else {
		p.portErr = toErr
	}
}

// parsePortMember reads a port member of a request. It reports whether the
// member was left out and, when it was given but is not an integer, the error
// AWS answers.
func parsePortMember(values []string, member string) (port int, omitted bool, err error) {
	if len(values) == 0 || strings.TrimSpace(values[0]) == "" {
		return 0, true, nil
	}

	port, convErr := strconv.Atoi(strings.TrimSpace(values[0]))
	if convErr != nil {
		return 0, false, &Error{
			Code:    errInvalidParameter,
			Message: fmt.Sprintf("Value (%s) for parameter %s is invalid. Invalid integer.", values[0], member),
		}
	}

	return port, false, nil
}
