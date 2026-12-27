package ec2

import (
	"encoding/xml"
	"net/http"

	"github.com/google/uuid"
)

// maxEgressOnlyGatewayResults is the largest MaxResults of
// DescribeEgressOnlyInternetGateways.
const maxEgressOnlyGatewayResults = 255

// egressOnlyGatewayActions are the egress-only internet gateway actions.
var egressOnlyGatewayActions = []string{
	"CreateEgressOnlyInternetGateway",
	"DeleteEgressOnlyInternetGateway",
	"DescribeEgressOnlyInternetGateways",
}

// XMLEgressOnlyInternetGateway represents an egress-only internet gateway in
// XML format.
type XMLEgressOnlyInternetGateway struct {
	EgressOnlyInternetGatewayID string                          `xml:"egressOnlyInternetGatewayId"`
	AttachmentSet               XMLInternetGatewayAttachmentSet `xml:"attachmentSet"`
	TagSet                      XMLTagSet                       `xml:"tagSet"`
}

// XMLCreateEgressOnlyInternetGatewayResponse is the XML response for
// CreateEgressOnlyInternetGateway.
type XMLCreateEgressOnlyInternetGatewayResponse struct {
	XMLName     xml.Name                     `xml:"CreateEgressOnlyInternetGatewayResponse"`
	Xmlns       string                       `xml:"xmlns,attr"`
	RequestID   string                       `xml:"requestId"`
	ClientToken string                       `xml:"clientToken,omitempty"`
	Gateway     XMLEgressOnlyInternetGateway `xml:"egressOnlyInternetGateway"`
}

// XMLDeleteEgressOnlyInternetGatewayResponse is the XML response for
// DeleteEgressOnlyInternetGateway.
type XMLDeleteEgressOnlyInternetGatewayResponse struct {
	XMLName    xml.Name `xml:"DeleteEgressOnlyInternetGatewayResponse"`
	Xmlns      string   `xml:"xmlns,attr"`
	RequestID  string   `xml:"requestId"`
	ReturnCode bool     `xml:"returnCode"`
}

// XMLDescribeEgressOnlyInternetGatewaysResponse is the XML response for
// DescribeEgressOnlyInternetGateways.
type XMLDescribeEgressOnlyInternetGatewaysResponse struct {
	XMLName   xml.Name                       `xml:"DescribeEgressOnlyInternetGatewaysResponse"`
	Xmlns     string                         `xml:"xmlns,attr"`
	RequestID string                         `xml:"requestId"`
	Gateways  []XMLEgressOnlyInternetGateway `xml:"egressOnlyInternetGatewaySet>item"`
	NextToken string                         `xml:"nextToken,omitempty"`
}

// egressOnlyGatewayHandlers returns the handlers of egressOnlyGatewayActions.
func (s *Service) egressOnlyGatewayHandlers() map[string]func(http.ResponseWriter, *http.Request) {
	return map[string]func(http.ResponseWriter, *http.Request){
		"CreateEgressOnlyInternetGateway":    s.CreateEgressOnlyInternetGateway,
		"DeleteEgressOnlyInternetGateway":    s.DeleteEgressOnlyInternetGateway,
		"DescribeEgressOnlyInternetGateways": s.DescribeEgressOnlyInternetGateways,
	}
}

// CreateEgressOnlyInternetGateway handles the CreateEgressOnlyInternetGateway
// action.
func (s *Service) CreateEgressOnlyInternetGateway(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	vpcID, clientToken := r.Form.Get("VpcId"), r.Form.Get("ClientToken")
	if !requireEC2Parameter(w, vpcID == "", "VpcId") {
		return
	}

	gateway, err := s.storage.CreateEgressOnlyInternetGateway(r.Context(), &CreateEgressOnlyInternetGatewayRequest{
		VpcID:       vpcID,
		ClientToken: clientToken,
		Tags:        parseTagSpecificationsForResourceType(r.Form, resourceTypeEgressOnlyGateway),
	})
	if err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, XMLCreateEgressOnlyInternetGatewayResponse{
		Xmlns:       ec2XMLNS,
		RequestID:   uuid.New().String(),
		ClientToken: clientToken,
		Gateway:     convertToXMLEgressOnlyGateway(gateway),
	})
}

// DeleteEgressOnlyInternetGateway handles the DeleteEgressOnlyInternetGateway
// action.
func (s *Service) DeleteEgressOnlyInternetGateway(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	id := r.Form.Get("EgressOnlyInternetGatewayId")
	if !requireEC2Parameter(w, id == "", "EgressOnlyInternetGatewayId") {
		return
	}

	if err := s.storage.DeleteEgressOnlyInternetGateway(r.Context(), id); err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, XMLDeleteEgressOnlyInternetGatewayResponse{
		Xmlns:      ec2XMLNS,
		RequestID:  uuid.New().String(),
		ReturnCode: true,
	})
}

// DescribeEgressOnlyInternetGateways handles the
// DescribeEgressOnlyInternetGateways action.
func (s *Service) DescribeEgressOnlyInternetGateways(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	gateways, err := s.storage.DescribeEgressOnlyInternetGateways(r.Context(),
		parseIndexedListFromForm(r.Form, "EgressOnlyInternetGatewayId"))
	if err != nil {
		handleError(w, err)

		return
	}

	gateways, next, err := describePage(egressOnlyGatewayFilters, gateways,
		func(g *EgressOnlyInternetGateway) string { return g.EgressOnlyInternetGatewayID },
		r.Form, maxEgressOnlyGatewayResults)
	if err != nil {
		handleError(w, err)

		return
	}

	out := make([]XMLEgressOnlyInternetGateway, 0, len(gateways))
	for _, gateway := range gateways {
		out = append(out, convertToXMLEgressOnlyGateway(gateway))
	}

	writeEC2XMLResponse(w, XMLDescribeEgressOnlyInternetGatewaysResponse{
		Xmlns:     ec2XMLNS,
		RequestID: uuid.New().String(),
		Gateways:  out,
		NextToken: next,
	})
}

// convertToXMLEgressOnlyGateway converts a gateway to its XML form.
func convertToXMLEgressOnlyGateway(g *EgressOnlyInternetGateway) XMLEgressOnlyInternetGateway {
	return XMLEgressOnlyInternetGateway{
		EgressOnlyInternetGatewayID: g.EgressOnlyInternetGatewayID,
		AttachmentSet: XMLInternetGatewayAttachmentSet{
			Items: []XMLInternetGatewayAttachment{{VpcID: g.VpcID, State: attachmentStateAttached}},
		},
		TagSet: convertToXMLTagSet(g.Tags),
	}
}
