package ec2

import (
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
)

// vpcEndpointActions are the VPC endpoint and prefix list actions.
var vpcEndpointActions = []string{
	"CreateVpcEndpoint",
	"ModifyVpcEndpoint",
	"DeleteVpcEndpoints",
	"DescribeVpcEndpoints",
	"DescribePrefixLists",
}

// vpcEndpointFilters are the DescribeVpcEndpoints filters.
var vpcEndpointFilters = filterTable[*VpcEndpoint]{
	held: map[string]func(*VpcEndpoint) []string{
		"ip-address-type":    func(e *VpcEndpoint) []string { return nonEmpty(e.IPAddressType) },
		"service-name":       func(e *VpcEndpoint) []string { return []string{e.ServiceName} },
		filterNameVPCID:      func(e *VpcEndpoint) []string { return []string{e.VpcID} },
		"vpc-endpoint-id":    func(e *VpcEndpoint) []string { return []string{e.VpcEndpointID} },
		"vpc-endpoint-state": fixedValue[*VpcEndpoint](stateAvailable),
		"vpc-endpoint-type":  func(e *VpcEndpoint) []string { return []string{e.VpcEndpointType} },
	},
	unheld: []string{"service-region"},
	tags:   func(e *VpcEndpoint) []Tag { return e.Tags },
}

// prefixListFilters are the DescribePrefixLists filters.
var prefixListFilters = filterTable[*PrefixList]{
	held: map[string]func(*PrefixList) []string{
		"prefix-list-id":   func(l *PrefixList) []string { return []string{l.PrefixListID} },
		"prefix-list-name": func(l *PrefixList) []string { return []string{l.PrefixListName} },
	},
}

// vpcEndpointHandlers returns the handlers of vpcEndpointActions.
func (s *Service) vpcEndpointHandlers() map[string]func(http.ResponseWriter, *http.Request) {
	return map[string]func(http.ResponseWriter, *http.Request){
		"CreateVpcEndpoint":    s.CreateVpcEndpoint,
		"ModifyVpcEndpoint":    s.ModifyVpcEndpoint,
		"DeleteVpcEndpoints":   s.DeleteVpcEndpoints,
		"DescribeVpcEndpoints": s.DescribeVpcEndpoints,
		"DescribePrefixLists":  s.DescribePrefixLists,
	}
}

// CreateVpcEndpoint handles the CreateVpcEndpoint action for Gateway, the
// default, and Interface endpoints.
func (s *Service) CreateVpcEndpoint(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	vpcID, serviceName := r.Form.Get("VpcId"), r.Form.Get("ServiceName")
	if !requireEC2Parameter(w, vpcID == "", "VpcId") || !requireEC2Parameter(w, serviceName == "", "ServiceName") {
		return
	}

	endpointType := r.Form.Get("VpcEndpointType")
	if endpointType == "" {
		endpointType = vpcEndpointTypeGateway
	}

	endpoint, err := s.storage.CreateVpcEndpoint(r.Context(), &CreateVpcEndpointRequest{
		VpcID:           vpcID,
		ServiceName:     serviceName,
		VpcEndpointType: endpointType,
		Tags:            parseTagSpecificationsForResourceType(r.Form, resourceTypeVpcEndpoint),
		Change:          parseVpcEndpointChange(r.Form, ""),
		ClientToken:     r.Form.Get("ClientToken"),
	})
	if err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, XMLCreateVpcEndpointResponse{
		Xmlns:       ec2XMLNS,
		RequestID:   uuid.New().String(),
		VpcEndpoint: s.convertToXMLVpcEndpoint(endpoint),
		ClientToken: r.Form.Get("ClientToken"),
	})
}

// ModifyVpcEndpoint handles the ModifyVpcEndpoint action.
func (s *Service) ModifyVpcEndpoint(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	id := r.Form.Get("VpcEndpointId")
	if !requireEC2Parameter(w, id == "", "VpcEndpointId") {
		return
	}

	err := s.storage.ModifyVpcEndpoint(r.Context(), &ModifyVpcEndpointRequest{
		VpcEndpointID: id,
		Change:        parseVpcEndpointChange(r.Form, "Add"),
	})
	if err != nil {
		handleError(w, err)

		return
	}

	writeActionReturn(w, "ModifyVpcEndpoint")
}

// parseVpcEndpointChange reads a change from the form. The lists of IDs to add
// are named with addPrefix, which is empty for a creation.
func parseVpcEndpointChange(form url.Values, addPrefix string) VpcEndpointChange {
	change := VpcEndpointChange{
		AddRouteTableIDs:       parseIndexedListFromForm(form, addPrefix+"RouteTableId"),
		RemoveRouteTableIDs:    parseIndexedListFromForm(form, "RemoveRouteTableId"),
		AddSubnetIDs:           parseIndexedListFromForm(form, addPrefix+"SubnetId"),
		RemoveSubnetIDs:        parseIndexedListFromForm(form, "RemoveSubnetId"),
		AddSecurityGroupIDs:    parseIndexedListFromForm(form, addPrefix+"SecurityGroupId"),
		RemoveSecurityGroupIDs: parseIndexedListFromForm(form, "RemoveSecurityGroupId"),
		PolicyDocument:         form.Get("PolicyDocument"),
		ResetPolicy:            form.Get("ResetPolicy") == valueTrue,
		PrivateDNS:             getFormBoolPtr(form, "PrivateDnsEnabled"),
		IPAddressType:          form.Get("IpAddressType"),
		DNSRecordIPType:        form.Get("DnsOptions.DnsRecordIpType"),
		SubnetIPv4:             make(map[string]string),
	}

	for _, config := range indexedGroups(form, "SubnetConfiguration") {
		if config["Ipv4"] != "" {
			change.SubnetIPv4[config["SubnetId"]] = config["Ipv4"]
		}
	}

	return change
}

// DeleteVpcEndpoints handles the DeleteVpcEndpoints action. An ID that names
// no endpoint is reported as unsuccessful and the others are deleted.
func (s *Service) DeleteVpcEndpoints(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	ids := parseIndexedListFromForm(r.Form, "VpcEndpointId")
	if !requireEC2Parameter(w, len(ids) == 0, "VpcEndpointId") {
		return
	}

	missing := s.storage.DeleteVpcEndpoints(r.Context(), ids)
	unsuccessful := make([]XMLUnsuccessfulItem, 0, len(missing))

	for _, id := range missing {
		unsuccessful = append(unsuccessful, XMLUnsuccessfulItem{
			ResourceID: id,
			Error: XMLUnsuccessfulError{
				Code:    errCodeInvalidVpcEndpointNotFound,
				Message: "The Vpc Endpoint '" + id + "' does not exist",
			},
		})
	}

	writeEC2XMLResponse(w, XMLDeleteVpcEndpointsResponse{
		Xmlns:        ec2XMLNS,
		RequestID:    uuid.New().String(),
		Unsuccessful: unsuccessful,
	})
}

// DescribeVpcEndpoints handles the DescribeVpcEndpoints action.
func (s *Service) DescribeVpcEndpoints(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	endpoints, err := s.storage.DescribeVpcEndpoints(r.Context(), parseIndexedListFromForm(r.Form, "VpcEndpointId"))
	if err != nil {
		handleError(w, err)

		return
	}

	page, next, err := describePage(vpcEndpointFilters, endpoints,
		func(e *VpcEndpoint) string { return e.VpcEndpointID }, r.Form, maxPageResults)
	if err != nil {
		handleError(w, err)

		return
	}

	items := make([]XMLVpcEndpoint, 0, len(page))
	for _, e := range page {
		items = append(items, s.convertToXMLVpcEndpoint(e))
	}

	writeEC2XMLResponse(w, XMLDescribeVpcEndpointsResponse{
		Xmlns:        ec2XMLNS,
		RequestID:    uuid.New().String(),
		VpcEndpoints: items,
		NextToken:    next,
	})
}

// DescribePrefixLists handles the DescribePrefixLists action.
func (s *Service) DescribePrefixLists(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	lists, err := s.storage.DescribePrefixLists(r.Context(), parseIndexedListFromForm(r.Form, "PrefixListId"))
	if err != nil {
		handleError(w, err)

		return
	}

	page, next, err := describePage(prefixListFilters, lists,
		func(l *PrefixList) string { return l.PrefixListID }, r.Form, maxPageResults)
	if err != nil {
		handleError(w, err)

		return
	}

	items := make([]XMLPrefixList, 0, len(page))
	for _, l := range page {
		items = append(items, XMLPrefixList(*l))
	}

	writeEC2XMLResponse(w, XMLDescribePrefixListsResponse{
		Xmlns:       ec2XMLNS,
		RequestID:   uuid.New().String(),
		PrefixLists: items,
		NextToken:   next,
	})
}

// convertToXMLVpcEndpoint converts an endpoint to its XML form.
func (s *Service) convertToXMLVpcEndpoint(e *VpcEndpoint) XMLVpcEndpoint {
	groups := make([]XMLGroupIdentifier, 0, len(e.Groups))
	for _, g := range e.Groups {
		groups = append(groups, XMLGroupIdentifier(g))
	}

	region, shortName := splitServiceName(e.ServiceName, s.region)

	out := XMLVpcEndpoint{
		VpcEndpointID:       e.VpcEndpointID,
		VpcEndpointType:     e.VpcEndpointType,
		VpcID:               e.VpcID,
		ServiceName:         e.ServiceName,
		ServiceRegion:       region,
		State:               stateAvailable,
		PolicyDocument:      e.PolicyDocument,
		RouteTableIDs:       e.RouteTableIDs,
		SubnetIDs:           e.SubnetIDs,
		Groups:              groups,
		IPAddressType:       e.IPAddressType,
		PrivateDNSEnabled:   e.PrivateDNS,
		NetworkInterfaceIDs: e.NetworkInterfaceIDs,
		DNSEntries:          endpointDNSEntries(e, region, shortName),
		CreationTimestamp:   formatEC2Time(e.CreateTime),
		TagSet:              convertToXMLTagSet(e.Tags),
		OwnerID:             service.AccountID(),
	}

	if e.DNSRecordIPType != "" {
		out.DNSOptions = &XMLVpcEndpointDNSOptions{DNSRecordIPType: e.DNSRecordIPType}
	}

	return out
}

// splitServiceName returns the region and the short name of an endpoint
// service. A name that does not carry them is its own short name, in the
// default region.
func splitServiceName(name, defaultRegion string) (region, shortName string) {
	rest, ok := strings.CutPrefix(name, awsServicePrefix)
	if !ok {
		return defaultRegion, name
	}

	region, shortName, ok = strings.Cut(rest, ".")
	// A region has hyphens, unlike the "vpce" of a custom endpoint service.
	if !ok || !strings.Contains(region, "-") {
		return defaultRegion, rest
	}

	return region, shortName
}

// endpointDNSEntries returns the names that reach the interfaces of an
// interface endpoint: its own name, and the public name of the service when
// private DNS is on.
func endpointDNSEntries(e *VpcEndpoint, region, shortName string) []XMLVpcEndpointDNSEntry {
	if e.VpcEndpointType != vpcEndpointTypeInterface || len(e.SubnetIDs) == 0 {
		return nil
	}

	own := XMLVpcEndpointDNSEntry{
		DNSName:      derivedID(e.VpcEndpointID+"-", e.ServiceName) + "." + shortName + "." + region + ".vpce.amazonaws.com",
		HostedZoneID: derivedID("Z", region),
	}

	if !e.PrivateDNS {
		return []XMLVpcEndpointDNSEntry{own}
	}

	// The labels of a service name are the reverse of those of its host name:
	// ecr.api answers at api.ecr.
	labels := strings.Split(shortName, ".")
	slices.Reverse(labels)

	return []XMLVpcEndpointDNSEntry{own, {
		DNSName:      strings.Join(labels, ".") + "." + region + ".amazonaws.com",
		HostedZoneID: derivedID("Z", e.VpcEndpointID),
	}}
}
