package ec2

import (
	"net/http"

	"github.com/google/uuid"
)

// CreateInternetGateway handles the CreateInternetGateway action.
func (s *Service) CreateInternetGateway(w http.ResponseWriter, r *http.Request) {
	var req CreateInternetGatewayRequest
	if !decodeEC2Request(w, r, &req) {
		return
	}

	igw, err := s.storage.CreateInternetGateway(r.Context(), &req)
	if err != nil {
		handleError(w, err)

		return
	}

	tags, ok := s.tagCreated(w, r, igw.InternetGatewayID, "internet-gateway")
	if !ok {
		return
	}

	igw.Tags = mergeTags(igw.Tags, tags)

	writeEC2XMLResponse(w, XMLCreateInternetGatewayResponse{
		Xmlns:           ec2XMLNS,
		RequestID:       uuid.New().String(),
		InternetGateway: convertToXMLInternetGateway(igw),
	})
}

// AttachInternetGateway handles the AttachInternetGateway action.
func (s *Service) AttachInternetGateway(w http.ResponseWriter, r *http.Request) {
	var req AttachInternetGatewayRequest
	if !decodeEC2Request(w, r, &req) {
		return
	}

	if !requireEC2Parameter(w, req.InternetGatewayID == "", "InternetGatewayId") {
		return
	}

	if !requireEC2Parameter(w, req.VpcID == "", "VpcId") {
		return
	}

	if err := s.storage.AttachInternetGateway(r.Context(), req.InternetGatewayID, req.VpcID); err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, XMLAttachInternetGatewayResponse{
		Xmlns:     ec2XMLNS,
		RequestID: uuid.New().String(),
		Return:    true,
	})
}

// DescribeInternetGateways handles the DescribeInternetGateways action. It
// honours InternetGatewayId.N, Filter.N, MaxResults and NextToken.
func (s *Service) DescribeInternetGateways(w http.ResponseWriter, r *http.Request) {
	var req DescribeInternetGatewaysRequest
	if !decodeEC2Request(w, r, &req) || !decodeEC2Form(w, r) {
		return
	}

	igws, err := s.storage.DescribeInternetGateways(r.Context(), req.InternetGatewayIDs)
	if err != nil {
		handleError(w, err)

		return
	}

	igws, next, err := describePage(internetGatewayFilters, igws,
		func(g *InternetGateway) string { return g.InternetGatewayID }, r.Form, maxPageResults)
	if err != nil {
		handleError(w, err)

		return
	}

	xmlIgws := make([]XMLInternetGateway, 0, len(igws))
	for _, igw := range igws {
		xmlIgws = append(xmlIgws, convertToXMLInternetGateway(igw))
	}

	writeEC2XMLResponse(w, XMLDescribeInternetGatewaysResponse{
		Xmlns:              ec2XMLNS,
		RequestID:          uuid.New().String(),
		InternetGatewaySet: XMLInternetGatewaySet{Items: xmlIgws},
		NextToken:          next,
	})
}

// convertToXMLInternetGateway converts an InternetGateway to XMLInternetGateway.
func convertToXMLInternetGateway(igw *InternetGateway) XMLInternetGateway {
	attachments := make([]XMLInternetGatewayAttachment, 0, len(igw.Attachments))
	for _, a := range igw.Attachments {
		attachments = append(attachments, XMLInternetGatewayAttachment(a))
	}

	return XMLInternetGateway{
		InternetGatewayID: igw.InternetGatewayID,
		AttachmentSet:     XMLInternetGatewayAttachmentSet{Items: attachments},
		TagSet:            convertToXMLTagSet(igw.Tags),
	}
}
