package ec2

import (
	"encoding/xml"
	"net/http"
	"net/url"

	"github.com/google/uuid"
)

// CreateSubnet handles the CreateSubnet action.
func (s *Service) CreateSubnet(w http.ResponseWriter, r *http.Request) {
	var req CreateSubnetRequest
	if !decodeEC2Request(w, r, &req) {
		return
	}

	if !requireEC2Parameter(w, req.VpcID == "", "VpcId") {
		return
	}

	if !requireEC2Parameter(w, req.CidrBlock == "", "CidrBlock") {
		return
	}

	req.Region = requestRegion(r, s.region)

	subnet, err := s.storage.CreateSubnet(r.Context(), &req)
	if err != nil {
		handleError(w, err)

		return
	}

	tags, ok := s.tagCreated(w, r, subnet.SubnetID, "subnet")
	if !ok {
		return
	}

	subnet.Tags = mergeTags(subnet.Tags, tags)

	writeEC2XMLResponse(w, XMLCreateSubnetResponse{
		Xmlns:     ec2XMLNS,
		RequestID: uuid.New().String(),
		Subnet:    convertToXMLSubnet(subnet),
	})
}

// DeleteSubnet handles the DeleteSubnet action.
func (s *Service) DeleteSubnet(w http.ResponseWriter, r *http.Request) {
	var req DeleteSubnetRequest
	if !decodeEC2Request(w, r, &req) {
		return
	}

	if !requireEC2Parameter(w, req.SubnetID == "", "SubnetId") {
		return
	}

	if err := s.storage.DeleteSubnet(r.Context(), req.SubnetID); err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, XMLDeleteSubnetResponse{
		Xmlns:     ec2XMLNS,
		RequestID: uuid.New().String(),
		Return:    true,
	})
}

// DescribeSubnets handles the DescribeSubnets action. It honours SubnetId.N,
// Filter.N, MaxResults and NextToken.
func (s *Service) DescribeSubnets(w http.ResponseWriter, r *http.Request) {
	var req DescribeSubnetsRequest
	if !decodeEC2Request(w, r, &req) || !decodeEC2Form(w, r) {
		return
	}

	subnets, err := s.storage.DescribeSubnets(r.Context(), req.SubnetIDs)
	if err != nil {
		handleError(w, err)

		return
	}

	subnets, next, err := describePage(subnetFilters(s.region), subnets,
		func(sn *Subnet) string { return sn.SubnetID }, r.Form, maxPageResults)
	if err != nil {
		handleError(w, err)

		return
	}

	xmlSubnets := make([]XMLSubnet, 0, len(subnets))
	for _, subnet := range subnets {
		xmlSubnets = append(xmlSubnets, convertToXMLSubnet(subnet))
	}

	writeEC2XMLResponse(w, XMLDescribeSubnetsResponse{
		Xmlns:     ec2XMLNS,
		RequestID: uuid.New().String(),
		SubnetSet: XMLSubnetSet{Items: xmlSubnets},
		NextToken: next,
	})
}

// ModifySubnetAttribute handles the ModifySubnetAttribute action.
func (s *Service) ModifySubnetAttribute(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	subnetID := r.Form.Get("SubnetId")
	if !requireEC2Parameter(w, subnetID == "", "SubnetId") {
		return
	}

	updates, err := subnetAttributeUpdates(r.Form)
	if err != nil {
		handleError(w, err)

		return
	}

	if err := s.storage.ModifySubnetAttribute(r.Context(), subnetID, updates); err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, struct {
		XMLName   xml.Name `xml:"ModifySubnetAttributeResponse"`
		Xmlns     string   `xml:"xmlns,attr"`
		RequestID string   `xml:"requestId"`
		Return    bool     `xml:"return"`
	}{Xmlns: ec2XMLNS, RequestID: uuid.New().String(), Return: true})
}

// subnetAttributeUpdates extracts MapPublicIpOnLaunch.Value and
// AssignIpv6AddressOnCreation.Value from the form.
func subnetAttributeUpdates(form url.Values) (SubnetAttributeUpdates, error) {
	bools := formBools{form: form}
	u := SubnetAttributeUpdates{
		MapPublicIPOnLaunch:         bools.get("MapPublicIpOnLaunch.Value"),
		AssignIPv6AddressOnCreation: bools.get("AssignIpv6AddressOnCreation.Value"),
	}

	return u, bools.err
}

// convertToXMLSubnet converts a Subnet to XMLSubnet.
func convertToXMLSubnet(subnet *Subnet) XMLSubnet {
	return XMLSubnet{
		SubnetID:                    subnet.SubnetID,
		VpcID:                       subnet.VpcID,
		CidrBlock:                   subnet.CidrBlock,
		AvailabilityZone:            subnet.AvailabilityZone,
		AvailabilityZoneID:          subnet.AvailabilityZoneID(),
		AvailableIPAddressCount:     subnet.AvailableIPAddressCount,
		State:                       subnet.State,
		MapPublicIPOnLaunch:         subnet.MapPublicIPOnLaunch,
		AssignIPv6AddressOnCreation: subnet.AssignIPv6AddressOnCreation,
		TagSet:                      convertToXMLTagSet(subnet.Tags),
	}
}
