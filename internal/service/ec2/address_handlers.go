package ec2

import (
	"fmt"
	"net/http"

	"github.com/google/uuid"
)

// addressFilters are the DescribeAddresses filters kumo evaluates, each
// mapped to the values an address holds for it. Tag filters are handled
// separately.
var addressFilters = map[string]func(*Address) []string{
	"allocation-id":              func(a *Address) []string { return []string{a.AllocationID} },
	"public-ip":                  func(a *Address) []string { return []string{a.PublicIP} },
	"domain":                     func(a *Address) []string { return []string{a.Domain} },
	"network-border-group":       func(a *Address) []string { return []string{a.NetworkBorderGroup} },
	"association-id":             func(a *Address) []string { return nonEmpty(a.AssociationID) },
	"instance-id":                func(a *Address) []string { return nonEmpty(a.InstanceID) },
	"network-interface-id":       func(a *Address) []string { return nonEmpty(a.NetworkInterfaceID) },
	"network-interface-owner-id": func(a *Address) []string { return nonEmpty(a.NetworkInterfaceOwnerID) },
	"private-ip-address":         func(a *Address) []string { return nonEmpty(a.PrivateIPAddress) },
}

// nonEmpty returns a one-element list holding s, or nil when s is empty so a
// filter on an attribute the resource lacks matches nothing.
func nonEmpty(s string) []string {
	if s == "" {
		return nil
	}

	return []string{s}
}

// filterAddresses returns the addresses that satisfy every filter, keeping
// their order. An unknown filter name is an error, as in AWS.
func filterAddresses(addrs []*Address, filters map[string][]string) ([]*Address, error) {
	if err := validateTaggedFilterNames(filters, filterNamesOf(addressFilters, "tag-key")...); err != nil {
		return nil, err
	}

	if len(filters) == 0 {
		return addrs, nil
	}

	out := make([]*Address, 0, len(addrs))

	for _, a := range addrs {
		if matchFilterValues(filters, func(name string) []string {
			if get, ok := addressFilters[name]; ok {
				return get(a)
			}

			return tagFilterValues(a.Tags, name)
		}) {
			out = append(out, a)
		}
	}

	return out, nil
}

// AllocateAddress handles the AllocateAddress action. Honoured parameters:
// Domain (vpc), PublicIpv4Pool (amazon), NetworkBorderGroup and
// TagSpecification.N for the elastic-ip resource type. Address,
// CustomerOwnedIpv4Pool and IpamPoolId need BYOIP infrastructure kumo does
// not model, and DryRun is not supported.
func (s *Service) AllocateAddress(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	addr, err := s.storage.AllocateAddress(r.Context(), &AllocateAddressRequest{
		Domain:             r.Form.Get("Domain"),
		PublicIPv4Pool:     r.Form.Get("PublicIpv4Pool"),
		NetworkBorderGroup: r.Form.Get("NetworkBorderGroup"),
		Tags:               parseTagSpecificationsForResourceType(r.Form, "elastic-ip"),
	})
	if err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, XMLAllocateAddressResponse{
		Xmlns:              ec2XMLNS,
		RequestID:          uuid.New().String(),
		PublicIP:           addr.PublicIP,
		AllocationID:       addr.AllocationID,
		PublicIPv4Pool:     addr.PublicIPv4Pool,
		NetworkBorderGroup: addr.NetworkBorderGroup,
		Domain:             addr.Domain,
	})
}

// ReleaseAddress handles the ReleaseAddress action. DryRun is not supported.
func (s *Service) ReleaseAddress(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	err := s.storage.ReleaseAddress(r.Context(), r.Form.Get("AllocationId"), r.Form.Get("PublicIp"), r.Form.Get("NetworkBorderGroup"))
	if err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, XMLReleaseAddressResponse{
		Xmlns:     ec2XMLNS,
		RequestID: uuid.New().String(),
		Return:    true,
	})
}

// AssociateAddress handles the AssociateAddress action. DryRun is not
// supported.
func (s *Service) AssociateAddress(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	associationID, err := s.storage.AssociateAddress(r.Context(), &AssociateAddressRequest{
		AllocationID:       r.Form.Get("AllocationId"),
		PublicIP:           r.Form.Get("PublicIp"),
		InstanceID:         r.Form.Get("InstanceId"),
		NetworkInterfaceID: r.Form.Get("NetworkInterfaceId"),
		PrivateIPAddress:   r.Form.Get("PrivateIpAddress"),
		AllowReassociation: getFormBoolPtr(r.Form, "AllowReassociation"),
	})
	if err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, XMLAssociateAddressResponse{
		Xmlns:         ec2XMLNS,
		RequestID:     uuid.New().String(),
		Return:        true,
		AssociationID: associationID,
	})
}

// DisassociateAddress handles the DisassociateAddress action. DryRun is not
// supported.
func (s *Service) DisassociateAddress(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	if err := s.storage.DisassociateAddress(r.Context(), r.Form.Get("AssociationId"), r.Form.Get("PublicIp")); err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, XMLDisassociateAddressResponse{
		Xmlns:     ec2XMLNS,
		RequestID: uuid.New().String(),
		Return:    true,
	})
}

// DescribeAddresses handles the DescribeAddresses action. Honoured:
// AllocationId.N, PublicIp.N and the allocation-id, association-id, domain,
// instance-id, network-border-group, network-interface-id,
// network-interface-owner-id, private-ip-address, public-ip, tag:<key> and
// tag-key filters. DryRun is not supported.
func (s *Service) DescribeAddresses(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	addrs, err := s.storage.DescribeAddresses(r.Context(),
		parseIndexedListFromForm(r.Form, "AllocationId"), parseIndexedListFromForm(r.Form, "PublicIp"))
	if err != nil {
		handleError(w, err)

		return
	}

	addrs, err = filterAddresses(addrs, parseFiltersFromForm(r.Form))
	if err != nil {
		handleError(w, err)

		return
	}

	items := make([]XMLAddress, 0, len(addrs))
	for _, a := range addrs {
		items = append(items, convertToXMLAddress(a))
	}

	writeEC2XMLResponse(w, XMLDescribeAddressesResponse{
		Xmlns:        ec2XMLNS,
		RequestID:    uuid.New().String(),
		AddressesSet: XMLAddressesSet{Items: items},
	})
}

const (
	// minAddressesAttributeMaxResults is the smallest MaxResults of
	// DescribeAddressesAttribute (EC2 API reference).
	minAddressesAttributeMaxResults = 1

	addressAttributeDomainName = "domain-name"
)

// DescribeAddressesAttribute handles the DescribeAddressesAttribute action.
// The only attribute AWS defines is domain-name, the reverse DNS record of an
// address; kumo holds none, so an address is reported without one. Honoured:
// AllocationId.N, Attribute, MaxResults and NextToken.
func (s *Service) DescribeAddressesAttribute(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	if attr := r.Form.Get("Attribute"); attr != "" && attr != addressAttributeDomainName {
		writeError(w, errInvalidParameter,
			fmt.Sprintf("Invalid value '%s' for attribute. Expected '%s'.", attr, addressAttributeDomainName),
			http.StatusBadRequest)

		return
	}

	page, err := parsePageRequest(r.Form, minAddressesAttributeMaxResults, maxPageResults)
	if err != nil {
		handleError(w, err)

		return
	}

	addrs, err := s.storage.DescribeAddresses(r.Context(), parseIndexedListFromForm(r.Form, "AllocationId"), nil)
	if err != nil {
		handleError(w, err)

		return
	}

	addrs, next, err := paginate(addrs, func(a *Address) string { return a.AllocationID }, page)
	if err != nil {
		handleError(w, err)

		return
	}

	items := make([]XMLAddressAttribute, 0, len(addrs))
	for _, a := range addrs {
		items = append(items, XMLAddressAttribute{PublicIP: a.PublicIP, AllocationID: a.AllocationID})
	}

	writeEC2XMLResponse(w, XMLDescribeAddressesAttributeResponse{
		Xmlns:      ec2XMLNS,
		RequestID:  uuid.New().String(),
		AddressSet: XMLAddressAttributeSet{Items: items},
		NextToken:  next,
	})
}

// convertToXMLAddress converts an Address to its wire form.
func convertToXMLAddress(a *Address) XMLAddress {
	return XMLAddress{
		InstanceID:              a.InstanceID,
		PublicIP:                a.PublicIP,
		AllocationID:            a.AllocationID,
		AssociationID:           a.AssociationID,
		Domain:                  a.Domain,
		NetworkInterfaceID:      a.NetworkInterfaceID,
		NetworkInterfaceOwnerID: a.NetworkInterfaceOwnerID,
		PrivateIPAddress:        a.PrivateIPAddress,
		TagSet:                  convertToXMLTagSet(a.Tags),
		PublicIPv4Pool:          a.PublicIPv4Pool,
		NetworkBorderGroup:      a.NetworkBorderGroup,
	}
}

// convertToXMLTagSet converts tags to their wire form.
func convertToXMLTagSet(tags []Tag) XMLTagSet {
	items := make([]XMLTag, 0, len(tags))
	for _, t := range tags {
		items = append(items, XMLTag(t))
	}

	return XMLTagSet{Items: items}
}
