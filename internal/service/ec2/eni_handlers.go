package ec2

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"
)

// minNetworkInterfacesMaxResults is the smallest MaxResults of
// DescribeNetworkInterfaces (EC2 API reference).
const minNetworkInterfacesMaxResults = 5

// CreateNetworkInterface handles the CreateNetworkInterface action. Honoured:
// SubnetId, Description, PrivateIpAddress, SecurityGroupId.N, InterfaceType
// and TagSpecification.N for the network-interface resource type. Secondary
// and IPv6 addresses, ClientToken and DryRun are not supported.
func (s *Service) CreateNetworkInterface(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	subnetID := r.Form.Get("SubnetId")
	if !requireEC2Parameter(w, subnetID == "", "SubnetId") {
		return
	}

	privateIP, err := requestedPrivateIP(r.Form)
	if err != nil {
		handleError(w, err)

		return
	}

	eni, err := s.storage.CreateNetworkInterface(r.Context(), &CreateNetworkInterfaceRequest{
		SubnetID:         subnetID,
		Description:      r.Form.Get("Description"),
		PrivateIPAddress: privateIP,
		InterfaceType:    r.Form.Get("InterfaceType"),
		SecurityGroupIDs: parseIndexedListFromForm(r.Form, "SecurityGroupId"),
		Tags:             parseTagSpecificationsForResourceType(r.Form, "network-interface"),
	})
	if err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, XMLCreateNetworkInterfaceResponse{
		Xmlns:            ec2XMLNS,
		RequestID:        uuid.New().String(),
		NetworkInterface: s.convertToXMLNetworkInterface(eni),
	})
}

// requestedPrivateIP returns the primary private IP the request asks for,
// given as PrivateIpAddress or as the one entry of PrivateIpAddresses.N. An
// interface holds one private address, so a request for secondary addresses
// is refused rather than ignored.
func requestedPrivateIP(form url.Values) (string, error) {
	ip := form.Get("PrivateIpAddress")

	var listed []string

	for key, values := range form {
		if rest, ok := strings.CutPrefix(key, "PrivateIpAddresses."); ok && strings.HasSuffix(rest, ".PrivateIpAddress") {
			listed = append(listed, values...)
		}
	}

	if len(listed) > 1 || form.Get("SecondaryPrivateIpAddressCount") != "" {
		return "", &Error{
			Code:    errInvalidParameter,
			Message: "Secondary private IP addresses are not supported",
		}
	}

	if len(listed) == 1 {
		if ip != "" && ip != listed[0] {
			return "", &Error{
				Code:    errCodeInvalidParameterCombination,
				Message: "PrivateIpAddress and PrivateIpAddresses name different addresses",
			}
		}

		ip = listed[0]
	}

	return ip, nil
}

// DeleteNetworkInterface handles the DeleteNetworkInterface action. DryRun is
// not supported.
func (s *Service) DeleteNetworkInterface(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	id := r.Form.Get("NetworkInterfaceId")
	if !requireEC2Parameter(w, id == "", "NetworkInterfaceId") {
		return
	}

	if err := s.storage.DeleteNetworkInterface(r.Context(), id); err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, XMLDeleteNetworkInterfaceResponse{
		Xmlns:     ec2XMLNS,
		RequestID: uuid.New().String(),
		Return:    true,
	})
}

// DescribeNetworkInterfaces handles the DescribeNetworkInterfaces action.
// Honoured: NetworkInterfaceId.N, MaxResults, NextToken and the
// network-interface-id, subnet-id, vpc-id, availability-zone, description,
// owner-id, status, mac-address, interface-type, private-ip-address,
// addresses.private-ip-address, group-id, group-name, association.*,
// tag:<key> and tag-key filters. DryRun is not supported.
func (s *Service) DescribeNetworkInterfaces(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	ids := parseIndexedListFromForm(r.Form, "NetworkInterfaceId")

	page, err := parsePageRequest(r.Form, minNetworkInterfacesMaxResults, maxPageResults)
	if err != nil {
		handleError(w, err)

		return
	}

	if len(ids) > 0 && page.MaxResults > 0 {
		writeError(w, errCodeInvalidParameterCombination,
			"The parameter NetworkInterfaceId cannot be used with the parameter MaxResults", http.StatusBadRequest)

		return
	}

	enis, err := s.storage.DescribeNetworkInterfaces(r.Context(), ids)
	if err != nil {
		handleError(w, err)

		return
	}

	enis, err = filterNetworkInterfaces(enis, parseFiltersFromForm(r.Form))
	if err != nil {
		handleError(w, err)

		return
	}

	enis, next, err := paginate(enis, func(n *NetworkInterface) string { return n.NetworkInterfaceID }, page)
	if err != nil {
		handleError(w, err)

		return
	}

	items := make([]XMLNetworkInterface, 0, len(enis))
	for _, eni := range enis {
		items = append(items, s.convertToXMLNetworkInterface(eni))
	}

	writeEC2XMLResponse(w, XMLDescribeNetworkInterfacesResponse{
		Xmlns:               ec2XMLNS,
		RequestID:           uuid.New().String(),
		NetworkInterfaceSet: XMLNetworkInterfaceSet{Items: items},
		NextToken:           next,
	})
}

// convertToXMLNetworkInterface converts a NetworkInterface to its wire form.
func (s *Service) convertToXMLNetworkInterface(eni *NetworkInterface) XMLNetworkInterface {
	groups := make([]XMLGroupIdentifier, 0, len(eni.Groups))
	for _, g := range eni.Groups {
		groups = append(groups, XMLGroupIdentifier(g))
	}

	dnsName := privateDNSName(s.region, eni.PrivateIPAddress)

	var assoc *XMLNetworkInterfaceAssociation

	if eni.Association != nil {
		assoc = &XMLNetworkInterfaceAssociation{
			PublicIP:      eni.Association.PublicIP,
			IPOwnerID:     "amazon",
			AllocationID:  eni.Association.AllocationID,
			AssociationID: eni.Association.AssociationID,
		}
	}

	return XMLNetworkInterface{
		NetworkInterfaceID: eni.NetworkInterfaceID,
		SubnetID:           eni.SubnetID,
		VpcID:              eni.VpcID,
		AvailabilityZone:   eni.AvailabilityZone,
		Description:        eni.Description,
		OwnerID:            eni.OwnerID,
		Status:             eni.Status,
		MacAddress:         eni.MacAddress,
		PrivateIPAddress:   eni.PrivateIPAddress,
		PrivateDNSName:     dnsName,
		SourceDestCheck:    eni.SourceDestCheck,
		GroupSet:           XMLGroupSet{Items: groups},
		Association:        assoc,
		TagSet:             convertToXMLTagSet(eni.Tags),
		PrivateIPAddressesSet: XMLNetworkInterfacePrivateIPSet{Items: []XMLNetworkInterfacePrivateIP{{
			PrivateIPAddress: eni.PrivateIPAddress,
			PrivateDNSName:   dnsName,
			Primary:          true,
			Association:      assoc,
		}}},
		InterfaceType: eni.InterfaceType,
	}
}
