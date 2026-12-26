package ec2

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
)

// Protocol numbers whose entries say what traffic of the protocol they apply to.
const (
	protocolNumberICMP   = "1"
	protocolNumberTCP    = "6"
	protocolNumberUDP    = "17"
	protocolNumberICMPv6 = "58"

	// allICMP stands for every ICMP type or code.
	allICMP = -1
)

// networkACLActions are the actions on network ACLs.
var networkACLActions = []string{
	"CreateNetworkAcl",
	"DeleteNetworkAcl",
	"DescribeNetworkAcls",
	"CreateNetworkAclEntry",
	"ReplaceNetworkAclEntry",
	"DeleteNetworkAclEntry",
	"ReplaceNetworkAclAssociation",
}

// networkACLHandlers returns the handlers of networkACLActions.
func (s *Service) networkACLHandlers() map[string]func(http.ResponseWriter, *http.Request) {
	return map[string]func(http.ResponseWriter, *http.Request){
		"CreateNetworkAcl":             s.CreateNetworkACL,
		"DeleteNetworkAcl":             s.DeleteNetworkACL,
		"DescribeNetworkAcls":          s.DescribeNetworkACLs,
		"CreateNetworkAclEntry":        s.CreateNetworkACLEntry,
		"ReplaceNetworkAclEntry":       s.ReplaceNetworkACLEntry,
		"DeleteNetworkAclEntry":        s.DeleteNetworkACLEntry,
		"ReplaceNetworkAclAssociation": s.ReplaceNetworkACLAssociation,
	}
}

// CreateNetworkACL handles the CreateNetworkAcl action. ClientToken makes the
// call idempotent; DryRun is not supported.
func (s *Service) CreateNetworkACL(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	vpcID := r.Form.Get("VpcId")
	if !requireEC2Parameter(w, vpcID == "", "VpcId") {
		return
	}

	acl, err := s.storage.CreateNetworkACL(r.Context(), vpcID,
		parseTagSpecificationsForResourceType(r.Form, resourceTypeNetworkACL),
		WithNetworkACLClientToken(r.Form.Get("ClientToken")))
	if err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, XMLCreateNetworkACLResponse{
		Xmlns:       ec2XMLNS,
		RequestID:   uuid.New().String(),
		NetworkACL:  convertToXMLNetworkACL(acl),
		ClientToken: r.Form.Get("ClientToken"),
	})
}

// DeleteNetworkACL handles the DeleteNetworkAcl action. DryRun is not
// supported.
func (s *Service) DeleteNetworkACL(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	id := r.Form.Get("NetworkAclId")
	if !requireEC2Parameter(w, id == "", "NetworkAclId") {
		return
	}

	if err := s.storage.DeleteNetworkACL(r.Context(), id); err != nil {
		handleError(w, err)

		return
	}

	writeActionReturn(w, "DeleteNetworkAcl")
}

// DescribeNetworkACLs handles the DescribeNetworkAcls action. Honoured:
// NetworkAclId.N, Filter.N, MaxResults and NextToken. DryRun is not supported.
func (s *Service) DescribeNetworkACLs(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	acls, err := s.storage.DescribeNetworkACLs(r.Context(), parseIndexedListFromForm(r.Form, "NetworkAclId"))
	if err != nil {
		handleError(w, err)

		return
	}

	acls, next, err := describePage(networkACLFilters, acls,
		func(a *NetworkACL) string { return a.NetworkACLID }, r.Form, maxPageResults)
	if err != nil {
		handleError(w, err)

		return
	}

	items := make([]XMLNetworkACL, 0, len(acls))
	for _, acl := range acls {
		items = append(items, convertToXMLNetworkACL(acl))
	}

	writeEC2XMLResponse(w, XMLDescribeNetworkACLsResponse{
		Xmlns:         ec2XMLNS,
		RequestID:     uuid.New().String(),
		NetworkACLSet: XMLNetworkACLSet{Items: items},
		NextToken:     next,
	})
}

// CreateNetworkACLEntry handles the CreateNetworkAclEntry action. DryRun is not
// supported.
func (s *Service) CreateNetworkACLEntry(w http.ResponseWriter, r *http.Request) {
	s.storeNetworkACLEntry(w, r, "CreateNetworkAclEntry", s.storage.CreateNetworkACLEntry)
}

// ReplaceNetworkACLEntry handles the ReplaceNetworkAclEntry action. DryRun is
// not supported.
func (s *Service) ReplaceNetworkACLEntry(w http.ResponseWriter, r *http.Request) {
	s.storeNetworkACLEntry(w, r, "ReplaceNetworkAclEntry", s.storage.ReplaceNetworkACLEntry)
}

// storeNetworkACLEntry reads the entry of the request and hands it to store.
func (s *Service) storeNetworkACLEntry(w http.ResponseWriter, r *http.Request, action string,
	store func(context.Context, string, *NetworkACLEntry) error,
) {
	if !decodeEC2Form(w, r) {
		return
	}

	id := r.Form.Get("NetworkAclId")
	if !requireEC2Parameter(w, id == "", "NetworkAclId") {
		return
	}

	entry, err := parseNetworkACLEntry(r.Form)
	if err != nil {
		handleError(w, err)

		return
	}

	if err := store(r.Context(), id, entry); err != nil {
		handleError(w, err)

		return
	}

	writeActionReturn(w, action)
}

// DeleteNetworkACLEntry handles the DeleteNetworkAclEntry action. DryRun is not
// supported.
func (s *Service) DeleteNetworkACLEntry(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	id := r.Form.Get("NetworkAclId")
	if !requireEC2Parameter(w, id == "", "NetworkAclId") {
		return
	}

	ruleNumber, egress, err := parseNetworkACLRuleKey(r.Form)
	if err != nil {
		handleError(w, err)

		return
	}

	if err := s.storage.DeleteNetworkACLEntry(r.Context(), id, ruleNumber, egress); err != nil {
		handleError(w, err)

		return
	}

	writeActionReturn(w, "DeleteNetworkAclEntry")
}

// ReplaceNetworkACLAssociation handles the ReplaceNetworkAclAssociation action.
// DryRun is not supported.
func (s *Service) ReplaceNetworkACLAssociation(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	associationID := r.Form.Get("AssociationId")
	if !requireEC2Parameter(w, associationID == "", "AssociationId") {
		return
	}

	id := r.Form.Get("NetworkAclId")
	if !requireEC2Parameter(w, id == "", "NetworkAclId") {
		return
	}

	newID, err := s.storage.ReplaceNetworkACLAssociation(r.Context(), associationID, id)
	if err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, XMLReplaceNetworkACLAssociationResponse{
		Xmlns:            ec2XMLNS,
		RequestID:        uuid.New().String(),
		NewAssociationID: newID,
	})
}

// parseNetworkACLRuleKey reads RuleNumber and Egress, which identify an entry.
func parseNetworkACLRuleKey(form url.Values) (int, bool, error) {
	ruleNumber, err := parseBoundedParameter(form, "RuleNumber", 1, maxNetworkACLRuleNumber)
	if err != nil {
		return 0, false, err
	}

	raw := form.Get("Egress")
	if raw == "" {
		return 0, false, missingParameterError("Egress")
	}

	egress, err := strconv.ParseBool(raw)
	if err != nil {
		return 0, false, invalidParameterValueError("Egress", raw)
	}

	return ruleNumber, egress, nil
}

// parseNetworkACLEntry reads the entry of CreateNetworkAclEntry and
// ReplaceNetworkAclEntry. Ports and ICMP types are kept only for the protocols
// they restrict.
func parseNetworkACLEntry(form url.Values) (*NetworkACLEntry, error) {
	ruleNumber, egress, err := parseNetworkACLRuleKey(form)
	if err != nil {
		return nil, err
	}

	entry := &NetworkACLEntry{RuleNumber: ruleNumber, Egress: egress, RuleAction: form.Get("RuleAction")}

	entry.Protocol, err = parseNetworkACLProtocol(form)
	if err != nil {
		return nil, err
	}

	switch entry.RuleAction {
	case ruleActionAllow, ruleActionDeny:
	case "":
		return nil, missingParameterError("RuleAction")
	default:
		return nil, invalidParameterValueError("RuleAction", entry.RuleAction)
	}

	if err := parseNetworkACLCidr(form, entry); err != nil {
		return nil, err
	}

	if err := parseNetworkACLTraffic(form, entry); err != nil {
		return nil, err
	}

	return entry, nil
}

// parseNetworkACLProtocol returns the protocol number of the entry. Names such
// as "udp" are accepted too: kumo's CLI sends them as they are typed, where the
// AWS CLI sends the number.
func parseNetworkACLProtocol(form url.Values) (string, error) {
	raw := strings.ToLower(form.Get("Protocol"))
	if raw == "" {
		return "", missingParameterError("Protocol")
	}

	if raw == "all" {
		return protocolAll, nil
	}

	for number, name := range protocolAliases {
		if raw == name {
			return number, nil
		}
	}

	number, err := strconv.Atoi(raw)
	if err != nil || number < -1 || number > maxProtocolNumber {
		return "", invalidParameterValueError("Protocol", raw)
	}

	return strconv.Itoa(number), nil
}

// parseNetworkACLCidr reads the one range of addresses of the entry.
func parseNetworkACLCidr(form url.Values, entry *NetworkACLEntry) error {
	ipv4, ipv6 := form.Get("CidrBlock"), form.Get("Ipv6CidrBlock")

	var err error

	switch {
	case ipv4 != "" && ipv6 != "":
		return &Error{
			Code:    errCodeInvalidParameterCombination,
			Message: "CidrBlock and Ipv6CidrBlock cannot be used together",
		}
	case ipv4 != "":
		entry.CidrBlock, err = canonicalCIDR(ipv4, false)
	case ipv6 != "":
		entry.IPv6CidrBlock, err = canonicalCIDR(ipv6, true)
	default:
		return missingParameterError("CidrBlock")
	}

	return err
}

// parseNetworkACLTraffic reads the ports of a TCP or UDP entry and the ICMP
// type and code of an ICMP one, which these protocols require.
func parseNetworkACLTraffic(form url.Values, entry *NetworkACLEntry) error {
	var err error

	switch {
	case entry.Protocol == protocolNumberTCP || entry.Protocol == protocolNumberUDP:
		entry.PortRange, err = parseNetworkACLPortRange(form)
	case entry.Protocol == protocolNumberICMP,
		entry.Protocol == protocolNumberICMPv6 && entry.IPv6CidrBlock != "":
		entry.ICMPTypeCode, err = parseNetworkACLICMP(form)
	}

	return err
}

// parseNetworkACLPortRange reads PortRange.From and PortRange.To.
func parseNetworkACLPortRange(form url.Values) (*NetworkACLPortRange, error) {
	from, err := parseBoundedParameter(form, "PortRange.From", 0, maxPort)
	if err != nil {
		return nil, err
	}

	to, err := parseBoundedParameter(form, "PortRange.To", from, maxPort)
	if err != nil {
		return nil, err
	}

	return &NetworkACLPortRange{From: from, To: to}, nil
}

// parseNetworkACLICMP reads Icmp.Code and Icmp.Type.
func parseNetworkACLICMP(form url.Values) (*NetworkACLICMPTypeCode, error) {
	code, err := parseBoundedParameter(form, "Icmp.Code", allICMP, maxICMPType)
	if err != nil {
		return nil, err
	}

	icmpType, err := parseBoundedParameter(form, "Icmp.Type", allICMP, maxICMPType)
	if err != nil {
		return nil, err
	}

	return &NetworkACLICMPTypeCode{Code: code, Type: icmpType}, nil
}

// parseBoundedParameter returns the required integer parameter, which must be
// within the bounds.
func parseBoundedParameter(form url.Values, name string, minimum, maximum int) (int, error) {
	raw := form.Get(name)
	if raw == "" {
		return 0, missingParameterError(name)
	}

	n, err := strconv.Atoi(raw)
	if err != nil || n < minimum || n > maximum {
		return 0, invalidParameterValueError(name, raw)
	}

	return n, nil
}

// missingParameterError is the error of a request without a required parameter.
func missingParameterError(name string) error {
	return &Error{Code: errCodeMissingParameter, Message: "The request must contain the parameter " + name}
}

// invalidParameterValueError is the error of a parameter with a value it cannot
// take.
func invalidParameterValueError(name, value string) error {
	return &Error{
		Code:    errInvalidParameter,
		Message: fmt.Sprintf("Value (%s) for parameter %s is invalid.", value, name),
	}
}

// convertToXMLNetworkACL converts a network ACL to its XML form.
func convertToXMLNetworkACL(acl *NetworkACL) XMLNetworkACL {
	entries := make([]XMLNetworkACLEntry, 0, len(acl.Entries))

	for i := range acl.Entries {
		e := &acl.Entries[i]
		entries = append(entries, XMLNetworkACLEntry{
			RuleNumber:    e.RuleNumber,
			Protocol:      e.Protocol,
			RuleAction:    e.RuleAction,
			Egress:        e.Egress,
			CidrBlock:     e.CidrBlock,
			IPv6CidrBlock: e.IPv6CidrBlock,
			ICMPTypeCode:  e.ICMPTypeCode,
			PortRange:     e.PortRange,
		})
	}

	associations := make([]XMLNetworkACLAssociation, 0, len(acl.Associations))
	for _, a := range acl.Associations {
		associations = append(associations, XMLNetworkACLAssociation(a))
	}

	return XMLNetworkACL{
		NetworkACLID:   acl.NetworkACLID,
		VpcID:          acl.VpcID,
		IsDefault:      acl.IsDefault,
		EntrySet:       XMLNetworkACLEntrySet{Items: entries},
		AssociationSet: XMLNetworkACLAssociationSet{Items: associations},
		TagSet:         convertToXMLTagSet(acl.Tags),
		OwnerID:        service.AccountID(),
	}
}
