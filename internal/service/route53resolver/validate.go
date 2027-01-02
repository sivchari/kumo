package route53resolver

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// The limits of the create requests, from the API reference.
const (
	maxCreatorRequestID = 255
	maxNameLength       = 64
	maxDomainName       = 256
	maxIDLength         = 64
	minIPAddresses      = 2
	maxIPAddresses      = 20
	maxProtocols        = 2
	maxTags             = 200

	// defaultTargetPort is the port of a target that names none.
	defaultTargetPort = 53

	errInvalidRequest = "InvalidRequestException"

	directionInbound           = "INBOUND"
	directionOutbound          = "OUTBOUND"
	directionInboundDelegation = "INBOUND_DELEGATION"

	ruleTypeForward   = "FORWARD"
	ruleTypeSystem    = "SYSTEM"
	ruleTypeRecursive = "RECURSIVE"
	ruleTypeDelegate  = "DELEGATE"

	protocolDo53    = "Do53"
	protocolDoH     = "DoH"
	protocolDoHFIPS = "DoH-FIPS"

	endpointTypeIPv4      = "IPV4"
	endpointTypeIPv6      = "IPV6"
	endpointTypeDualStack = "DUALSTACK"
)

var (
	directions    = []string{directionInbound, directionOutbound, directionInboundDelegation}
	ruleTypes     = []string{ruleTypeForward, ruleTypeSystem, ruleTypeRecursive, ruleTypeDelegate}
	protocols     = []string{protocolDo53, protocolDoH, protocolDoHFIPS}
	endpointTypes = []string{endpointTypeIPv4, endpointTypeIPv6, endpointTypeDualStack}

	// namePattern is the Name pattern of the API reference, whose other half,
	// that a name is not all digits, is digitsPattern.
	namePattern   = regexp.MustCompile(`^[a-zA-Z0-9\-_' ]+$`)
	digitsPattern = regexp.MustCompile(`^\d+$`)
)

// invalidParameter returns the error for a value the request may not have.
func invalidParameter(format string, args ...any) error {
	return &ResolverError{Code: errInvalidParameter, Message: fmt.Sprintf(format, args...)}
}

// checkLength checks that the value of field has min to max characters.
func checkLength(field, value string, minLength, maxLength int) error {
	if len(value) < minLength {
		return invalidParameter("%s is required", field)
	}

	if len(value) > maxLength {
		return invalidParameter("%s must have at most %d characters", field, maxLength)
	}

	return nil
}

// checkName checks the Name of an endpoint or a rule, which may be empty.
func checkName(name string) error {
	if name == "" {
		return nil
	}

	if len(name) > maxNameLength || !namePattern.MatchString(name) || digitsPattern.MatchString(name) {
		return invalidParameter("Name '%s' is not valid", name)
	}

	return nil
}

// checkOneOf checks that the value of field is one of the allowed ones.
func checkOneOf(field, value string, allowed []string) error {
	if !slices.Contains(allowed, value) {
		return invalidParameter("%s must be one of %s", field, strings.Join(allowed, ", "))
	}

	return nil
}

// checkTags checks the tags of a create request. The create operations do not
// list InvalidTagException, which TagResource answers for a bad tag.
func checkTags(tags []Tag) error {
	if err := checkTagCount(tags); err != nil {
		return err
	}

	if i := invalidTagIndex(tags); i >= 0 {
		return invalidParameter("Tag '%s' is not valid", tags[i].Key)
	}

	return nil
}

// checkAddresses checks the IpAddresses of an endpoint. The service requires two
// although the minimum of the parameter was once one.
func checkAddresses(addresses []IPAddressRequest) error {
	if len(addresses) < minIPAddresses || len(addresses) > maxIPAddresses {
		return invalidParameter("IpAddresses must have %d to %d items", minIPAddresses, maxIPAddresses)
	}

	if slices.ContainsFunc(addresses, func(a IPAddressRequest) bool { return a.SubnetID == "" }) {
		return invalidParameter("SubnetId is required")
	}

	return nil
}

// checkSecurityGroups checks the SecurityGroupIds of an endpoint.
func checkSecurityGroups(ids []string) error {
	if len(ids) == 0 {
		return invalidParameter("SecurityGroupIds is required")
	}

	for _, id := range ids {
		if err := checkLength("SecurityGroupIds", id, 1, maxIDLength); err != nil {
			return err
		}
	}

	return nil
}

// checkProtocols checks the Protocols of an endpoint. DoH-FIPS is for inbound
// endpoints only, and delegation inbound endpoints take Do53 only.
func checkProtocols(direction string, requested []string) error {
	if len(requested) > maxProtocols {
		return invalidParameter("Protocols must have at most %d items", maxProtocols)
	}

	for _, protocol := range requested {
		if err := checkOneOf("Protocols", protocol, protocols); err != nil {
			return err
		}

		if protocol == protocolDoHFIPS && direction != directionInbound {
			return invalidParameter("%s is for inbound endpoints only", protocolDoHFIPS)
		}

		if protocol != protocolDo53 && direction == directionInboundDelegation {
			return invalidParameter("Delegation inbound endpoints take %s only", protocolDo53)
		}
	}

	return nil
}

// checkEndpointRequest checks the values of a CreateResolverEndpoint request.
func checkEndpointRequest(req *CreateResolverEndpointRequest) error {
	endpointType := req.ResolverEndpointType
	if endpointType == "" {
		endpointType = endpointTypeIPv4
	}

	for _, err := range []error{
		checkLength("CreatorRequestId", req.CreatorRequestID, 1, maxCreatorRequestID),
		checkOneOf("Direction", req.Direction, directions),
		checkName(req.Name),
		checkAddresses(req.IPAddresses),
		checkSecurityGroups(req.SecurityGroupIDs),
		checkOneOf("ResolverEndpointType", endpointType, endpointTypes),
		checkProtocols(req.Direction, req.Protocols),
		checkEndpointSettings(req.Direction, &req.EndpointSettings),
		checkTags(req.Tags),
	} {
		if err != nil {
			return err
		}
	}

	return nil
}

// checkRuleType checks the RuleType of a new rule and that its TargetIps agree
// with it.
func checkRuleType(ruleType string, targets []TargetAddress) error {
	if err := checkOneOf("RuleType", ruleType, ruleTypes); err != nil {
		return err
	}

	if ruleType == ruleTypeRecursive {
		return &ResolverError{Code: errInvalidRequest, Message: "Only Resolver can create rules of type RECURSIVE"}
	}

	if ruleType != ruleTypeForward && len(targets) > 0 {
		return &ResolverError{Code: errInvalidRequest, Message: "TargetIps is for rules of type FORWARD only"}
	}

	return nil
}

// checkRuleDomain checks that a new rule names its domain. The API reference
// marks DomainName and DelegationRecord optional, and the Developer Guide has
// the delegation record for DELEGATE rules only. Such a rule is accepted with
// either, as neither page says which it must have.
func checkRuleDomain(req *CreateResolverRuleRequest) error {
	if req.RuleType != ruleTypeDelegate {
		if req.DelegationRecord != "" {
			return &ResolverError{Code: errInvalidRequest, Message: "DelegationRecord is for rules of type DELEGATE only"}
		}

		return checkLength("DomainName", req.DomainName, 1, maxDomainName)
	}

	if req.DomainName == "" && req.DelegationRecord == "" {
		return invalidParameter("DelegationRecord or DomainName is required")
	}

	if err := checkLength("DomainName", req.DomainName, 0, maxDomainName); err != nil {
		return err
	}

	return checkLength("DelegationRecord", req.DelegationRecord, 0, maxDomainName)
}

// checkRuleUpdate checks the values of an UpdateResolverRule request.
func checkRuleUpdate(req *UpdateResolverRuleRequest) error {
	if err := checkLength("ResolverRuleId", req.ResolverRuleID, 1, maxIDLength); err != nil {
		return err
	}

	config := req.Config
	if config == nil {
		return invalidParameter("Config is required")
	}

	if config.TargetIPs != nil && len(config.TargetIPs) == 0 {
		return invalidParameter("TargetIps must have at least 1 item")
	}

	if config.Name != nil {
		if err := checkName(*config.Name); err != nil {
			return err
		}
	}

	return checkLength("ResolverEndpointId", config.ResolverEndpointID, 0, maxIDLength)
}

// checkRuleRequest checks the values of a CreateResolverRule request.
func checkRuleRequest(req *CreateResolverRuleRequest) error {
	for _, err := range []error{
		checkLength("CreatorRequestId", req.CreatorRequestID, 1, maxCreatorRequestID),
		checkRuleType(req.RuleType, req.TargetIPs),
		checkRuleDomain(req),
		checkName(req.Name),
		checkLength("ResolverEndpointId", req.ResolverEndpointID, 0, maxIDLength),
		checkTags(req.Tags),
	} {
		if err != nil {
			return err
		}
	}

	return nil
}
