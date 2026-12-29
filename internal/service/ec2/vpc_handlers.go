package ec2

import (
	"encoding/xml"
	"net/http"
	"net/url"

	"github.com/google/uuid"
)

// CreateVpc handles the CreateVpc action.
func (s *Service) CreateVpc(w http.ResponseWriter, r *http.Request) {
	var req CreateVpcRequest
	if !decodeEC2Request(w, r, &req) {
		return
	}

	if !requireEC2Parameter(w, req.CidrBlock == "", "CidrBlock") {
		return
	}

	vpc, err := s.storage.CreateVpc(r.Context(), &req)
	if err != nil {
		handleError(w, err)

		return
	}

	tags, ok := s.tagCreated(w, r, vpc.VpcID, "vpc")
	if !ok {
		return
	}

	vpc.Tags = mergeTags(vpc.Tags, tags)

	writeEC2XMLResponse(w, XMLCreateVpcResponse{
		Xmlns:     ec2XMLNS,
		RequestID: uuid.New().String(),
		Vpc:       convertToXMLVpc(vpc),
	})
}

// DeleteVpc handles the DeleteVpc action.
func (s *Service) DeleteVpc(w http.ResponseWriter, r *http.Request) {
	var req DeleteVpcRequest
	if !decodeEC2Request(w, r, &req) {
		return
	}

	if !requireEC2Parameter(w, req.VpcID == "", "VpcId") {
		return
	}

	if err := s.storage.DeleteVpc(r.Context(), req.VpcID); err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, XMLDeleteVpcResponse{
		Xmlns:     ec2XMLNS,
		RequestID: uuid.New().String(),
		Return:    true,
	})
}

// DescribeVpcs handles the DescribeVpcs action. It honours VpcId.N, Filter.N,
// MaxResults and NextToken.
func (s *Service) DescribeVpcs(w http.ResponseWriter, r *http.Request) {
	var req DescribeVpcsRequest
	if !decodeEC2Request(w, r, &req) || !decodeEC2Form(w, r) {
		return
	}

	vpcs, err := s.storage.DescribeVpcs(r.Context(), req.VpcIDs)
	if err != nil {
		handleError(w, err)

		return
	}

	vpcs, next, err := describePage(vpcFilters, vpcs, func(v *Vpc) string { return v.VpcID }, r.Form, maxPageResults)
	if err != nil {
		handleError(w, err)

		return
	}

	xmlVpcs := make([]XMLVpc, 0, len(vpcs))
	for _, vpc := range vpcs {
		xmlVpcs = append(xmlVpcs, convertToXMLVpc(vpc))
	}

	writeEC2XMLResponse(w, XMLDescribeVpcsResponse{
		Xmlns:     ec2XMLNS,
		RequestID: uuid.New().String(),
		VpcSet:    XMLVpcSet{Items: xmlVpcs},
		NextToken: next,
	})
}

// ModifyVpcAttribute handles the ModifyVpcAttribute action. AWS modifies one
// attribute per call; the handler updates only the fields the request supplies.
func (s *Service) ModifyVpcAttribute(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	vpcID := r.Form.Get("VpcId")
	if !requireEC2Parameter(w, vpcID == "", "VpcId") {
		return
	}

	updates, err := vpcAttributeUpdates(r.Form)
	if err != nil {
		handleError(w, err)

		return
	}

	if err := s.storage.ModifyVpcAttribute(r.Context(), vpcID, updates); err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, struct {
		XMLName   xml.Name `xml:"ModifyVpcAttributeResponse"`
		Xmlns     string   `xml:"xmlns,attr"`
		RequestID string   `xml:"requestId"`
		Return    bool     `xml:"return"`
	}{Xmlns: ec2XMLNS, RequestID: uuid.New().String(), Return: true})
}

// DescribeVpcAttribute returns one of EnableDnsHostnames, EnableDnsSupport, or
// EnableNetworkAddressUsageMetrics. The attribute name in the request uses
// the AWS lowercase-camel form (e.g. "enableDnsHostnames").
func (s *Service) DescribeVpcAttribute(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	vpcID := r.Form.Get("VpcId")
	attribute := r.Form.Get("Attribute")

	if vpcID == "" || attribute == "" {
		writeError(w, errInvalidParameter, "VpcId and Attribute are required", http.StatusBadRequest)

		return
	}

	vpcs, err := s.storage.DescribeVpcs(r.Context(), []string{vpcID})
	if err != nil {
		handleError(w, err)

		return
	}

	if len(vpcs) == 0 {
		writeError(w, errCodeInvalidVpcIDNotFound, "The vpc ID '"+vpcID+"' does not exist", http.StatusBadRequest)

		return
	}

	vpc := vpcs[0]

	resp := struct {
		XMLName                          xml.Name      `xml:"DescribeVpcAttributeResponse"`
		Xmlns                            string        `xml:"xmlns,attr"`
		RequestID                        string        `xml:"requestId"`
		VpcID                            string        `xml:"vpcId"`
		EnableDNSHostnames               *xmlBoolValue `xml:"enableDnsHostnames,omitempty"`
		EnableDNSSupport                 *xmlBoolValue `xml:"enableDnsSupport,omitempty"`
		EnableNetworkAddressUsageMetrics *xmlBoolValue `xml:"enableNetworkAddressUsageMetrics,omitempty"`
	}{Xmlns: ec2XMLNS, RequestID: uuid.New().String(), VpcID: vpc.VpcID}

	switch attribute {
	case "enableDnsHostnames":
		resp.EnableDNSHostnames = &xmlBoolValue{Value: vpc.EnableDNSHostnames}
	case "enableDnsSupport":
		resp.EnableDNSSupport = &xmlBoolValue{Value: vpc.EnableDNSSupport}
	case "enableNetworkAddressUsageMetrics":
		resp.EnableNetworkAddressUsageMetrics = &xmlBoolValue{Value: false}
	default:
		writeError(w, errInvalidParameter, "Unsupported attribute: "+attribute, http.StatusBadRequest)

		return
	}

	writeEC2XMLResponse(w, resp)
}

// xmlBoolValue wraps a boolean in the AWS <value>true</value> child shape.
type xmlBoolValue struct {
	Value bool `xml:"value"`
}

// vpcAttributeUpdates extracts EnableDnsHostnames.Value and EnableDnsSupport.Value
// from the form, returning a struct with only the supplied fields populated.
func vpcAttributeUpdates(form url.Values) (VpcAttributeUpdates, error) {
	bools := formBools{form: form}
	u := VpcAttributeUpdates{
		EnableDNSHostnames: bools.get("EnableDnsHostnames.Value"),
		EnableDNSSupport:   bools.get("EnableDnsSupport.Value"),
	}

	return u, bools.err
}

// convertToXMLVpc converts a Vpc to XMLVpc.
func convertToXMLVpc(vpc *Vpc) XMLVpc {
	associations := make([]XMLVpcCidrBlockAssociation, 0, len(vpc.CidrBlockAssociations))
	for _, a := range vpc.CidrBlockAssociations {
		associations = append(associations, convertToXMLVpcAssociation(a))
	}

	return XMLVpc{
		VpcID:           vpc.VpcID,
		CidrBlock:       vpc.CidrBlock,
		State:           vpc.State,
		IsDefault:       vpc.IsDefault,
		InstanceTenancy: vpc.InstanceTenancy,
		TagSet:          convertToXMLTagSet(vpc.Tags),

		CidrBlockAssociationSet: XMLVpcCidrBlockAssociationSet{Items: associations},
	}
}
