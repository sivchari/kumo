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
	"DescribeVpcEndpointServices",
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
		"service-region":     func(e *VpcEndpoint) []string { return []string{e.ServiceRegion} },
	},
	tags: func(e *VpcEndpoint) []Tag { return e.Tags },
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
		"CreateVpcEndpoint":           s.CreateVpcEndpoint,
		"ModifyVpcEndpoint":           s.ModifyVpcEndpoint,
		"DeleteVpcEndpoints":          s.DeleteVpcEndpoints,
		"DescribeVpcEndpoints":        s.DescribeVpcEndpoints,
		"DescribeVpcEndpointServices": s.DescribeVpcEndpointServices,
		"DescribePrefixLists":         s.DescribePrefixLists,
	}
}

// DescribeVpcEndpointServices handles the DescribeVpcEndpointServices action
// for the services of AWS.
func (s *Service) DescribeVpcEndpointServices(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	services, err := selectEndpointServices(requestRegion(r, s.region),
		parseIndexedListFromForm(r.Form, "ServiceName"), parseIndexedListFromForm(r.Form, "ServiceRegion"))
	if err != nil {
		handleError(w, err)

		return
	}

	page, next, err := describePage(endpointServiceFilters, services, (*endpointService).key, r.Form, maxPageResults)
	if err != nil {
		handleError(w, err)

		return
	}

	names := make([]string, 0, len(page))
	details := make([]XMLServiceDetail, 0, len(page))

	// Endpoints go into the subnets of the client, which are in zones of the
	// region its requests are signed for.
	zones := zonesInRegion(requestRegion(r, s.region))

	for _, svc := range page {
		names = append(names, svc.name)
		details = append(details, convertToXMLServiceDetail(svc, zones))
	}

	writeEC2XMLResponse(w, XMLDescribeVpcEndpointServicesResponse{
		Xmlns:          ec2XMLNS,
		RequestID:      uuid.New().String(),
		ServiceNames:   slices.Compact(names),
		ServiceDetails: details,
		NextToken:      next,
	})
}

// convertToXMLServiceDetail converts an endpoint service, available in the
// zones, to its XML form.
func convertToXMLServiceDetail(svc *endpointService, zones []*zoneInfo) XMLServiceDetail {
	endpoint := &VpcEndpoint{ServiceName: svc.name, ServiceRegion: svc.region}
	out := XMLServiceDetail{
		ServiceName:                svc.name,
		ServiceID:                  derivedID("vpce-svc-", svc.name+" "+svc.kind),
		ServiceType:                []XMLServiceTypeDetail{{ServiceType: svc.kind}},
		ServiceRegion:              svc.region,
		Owner:                      endpointServiceOwner,
		VpcEndpointPolicySupported: true,
		SupportedIPAddressTypes:    []string{ipAddressTypeIPv4},
	}

	for _, zone := range zones {
		out.AvailabilityZones = append(out.AvailabilityZones, zone.Name)
		out.AvailabilityZoneIDs = append(out.AvailabilityZoneIDs, zone.ID)
	}

	if svc.kind == vpcEndpointTypeGateway {
		out.BaseEndpointDNSNames = []string{serviceDNSName(endpoint)}

		return out
	}

	out.BaseEndpointDNSNames = []string{
		shortServiceName(endpoint) + "." + svc.region + ".vpce." + dnsSuffix(svc.region),
	}
	out.PrivateDNSName = serviceDNSName(endpoint)

	for _, name := range privateDNSNames(endpoint) {
		out.PrivateDNSNames = append(out.PrivateDNSNames, XMLPrivateDNSDetails{PrivateDNSName: name})
	}

	out.PrivateDNSNameVerificationState = "verified"

	return out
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

	change, err := parseVpcEndpointChange(r.Form, "")
	if err != nil {
		handleError(w, err)

		return
	}

	endpoint, err := s.storage.CreateVpcEndpoint(r.Context(), &CreateVpcEndpointRequest{
		Region:          requestRegion(r, s.region),
		VpcID:           vpcID,
		ServiceName:     serviceName,
		ServiceRegion:   r.Form.Get("ServiceRegion"),
		VpcEndpointType: endpointType,
		Tags:            parseTagSpecificationsForResourceType(r.Form, resourceTypeVpcEndpoint),
		Change:          change,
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

	change, err := parseVpcEndpointChange(r.Form, "Add")
	if err != nil {
		handleError(w, err)

		return
	}

	err = s.storage.ModifyVpcEndpoint(r.Context(), &ModifyVpcEndpointRequest{VpcEndpointID: id, Change: change})
	if err != nil {
		handleError(w, err)

		return
	}

	writeActionReturn(w, "ModifyVpcEndpoint")
}

// parseVpcEndpointChange reads a change from the form. The lists of IDs to add
// are named with addPrefix, which is empty for a creation.
func parseVpcEndpointChange(form url.Values, addPrefix string) (VpcEndpointChange, error) {
	bools := formBools{form: form}
	change := VpcEndpointChange{
		AddRouteTableIDs:       parseIndexedListFromForm(form, addPrefix+"RouteTableId"),
		RemoveRouteTableIDs:    parseIndexedListFromForm(form, "RemoveRouteTableId"),
		AddSubnetIDs:           parseIndexedListFromForm(form, addPrefix+"SubnetId"),
		RemoveSubnetIDs:        parseIndexedListFromForm(form, "RemoveSubnetId"),
		AddSecurityGroupIDs:    parseIndexedListFromForm(form, addPrefix+"SecurityGroupId"),
		RemoveSecurityGroupIDs: parseIndexedListFromForm(form, "RemoveSecurityGroupId"),
		PolicyDocument:         form.Get("PolicyDocument"),
		ResetPolicy:            form.Get("ResetPolicy") == valueTrue,
		PrivateDNS:             bools.get("PrivateDnsEnabled"),
		IPAddressType:          form.Get("IpAddressType"),
		DNSRecordIPType:        form.Get("DnsOptions.DnsRecordIpType"),
		SubnetIPv4:             make(map[string]string),
	}

	for _, config := range indexedGroups(form, "SubnetConfiguration") {
		if config["Ipv4"] != "" {
			change.SubnetIPv4[config["SubnetId"]] = config["Ipv4"]
		}
	}

	return change, bools.err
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

	lists, err := s.storage.DescribePrefixLists(r.Context(), requestRegion(r, s.region),
		parseIndexedListFromForm(r.Form, "PrefixListId"))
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

	out := XMLVpcEndpoint{
		VpcEndpointID:       e.VpcEndpointID,
		VpcEndpointType:     e.VpcEndpointType,
		VpcID:               e.VpcID,
		ServiceName:         e.ServiceName,
		ServiceRegion:       e.ServiceRegion,
		State:               stateAvailable,
		PolicyDocument:      e.PolicyDocument,
		RouteTableIDs:       e.RouteTableIDs,
		SubnetIDs:           e.SubnetIDs,
		Groups:              groups,
		IPAddressType:       e.IPAddressType,
		PrivateDNSEnabled:   e.PrivateDNS,
		NetworkInterfaceIDs: e.NetworkInterfaceIDs,
		DNSEntries:          endpointDNSEntries(e),
		CreationTimestamp:   formatEC2Time(e.CreateTime),
		TagSet:              convertToXMLTagSet(e.Tags),
		OwnerID:             service.AccountID(),
	}

	if e.DNSRecordIPType != "" {
		out.DNSOptions = &XMLVpcEndpointDNSOptions{DNSRecordIPType: e.DNSRecordIPType}
	}

	return out
}

// endpointDNSEntries returns the names that reach the interfaces of an
// interface endpoint: its own name, and the private DNS names of the service
// when private DNS is on.
func endpointDNSEntries(e *VpcEndpoint) []XMLVpcEndpointDNSEntry {
	if e.VpcEndpointType != vpcEndpointTypeInterface || len(e.SubnetIDs) == 0 {
		return nil
	}

	region := e.ServiceRegion
	own := XMLVpcEndpointDNSEntry{
		DNSName: derivedID(e.VpcEndpointID+"-", e.ServiceName) + "." + shortServiceName(e) + "." + region +
			".vpce." + dnsSuffix(region),
		HostedZoneID: derivedID("Z", region),
	}

	entries := []XMLVpcEndpointDNSEntry{own}
	if !e.PrivateDNS {
		return entries
	}

	for _, name := range privateDNSNames(e) {
		entries = append(entries, XMLVpcEndpointDNSEntry{DNSName: name, HostedZoneID: derivedID("Z", e.VpcEndpointID)})
	}

	return entries
}

// shortServiceName returns the service name without the parts that every AWS
// host name has.
func shortServiceName(e *VpcEndpoint) string {
	name := strings.TrimPrefix(e.ServiceName, chinaNamePrefix)

	return strings.TrimPrefix(strings.TrimPrefix(name, awsServicePrefix), e.ServiceRegion+".")
}

// serviceDNSName returns the public name of the service, the first of its
// private DNS names.
func serviceDNSName(e *VpcEndpoint) string {
	return privateDNSNames(e)[0]
}

// privateDNSNames returns the public names of the service, which private DNS
// resolves to the endpoint.
func privateDNSNames(e *VpcEndpoint) []string {
	hosts, ok := privateDNSHosts[shortServiceName(e)]
	if !ok {
		return []string{reversedDNSName(e)}
	}

	names := make([]string, 0, len(hosts))
	for _, host := range hosts {
		names = append(names, host+"."+e.ServiceRegion+"."+dnsSuffix(e.ServiceRegion))
	}

	return names
}

// reversedDNSName returns the host name that the labels of the service name
// spell in reverse: ecr.api answers at api.ecr, and aws.api.us-east-1.qbusiness
// at qbusiness.us-east-1.api.aws.
func reversedDNSName(e *VpcEndpoint) string {
	name := e.ServiceName

	whole := strings.HasPrefix(name, awsNamePrefix)
	if !whole {
		name = shortServiceName(e)
	}

	labels := strings.Split(name, ".")
	slices.Reverse(labels)
	host := strings.Join(labels, ".")

	switch {
	case whole:
		return host
	case serviceNameRegion(e.ServiceName, "") == "":
		return host + "." + dnsSuffix(e.ServiceRegion)
	default:
		return host + "." + e.ServiceRegion + "." + dnsSuffix(e.ServiceRegion)
	}
}

func dnsSuffix(region string) string {
	if chinaRegion(region) {
		return "amazonaws.com.cn"
	}

	return "amazonaws.com"
}
