package ec2

import (
	"net/http"

	"github.com/google/uuid"
)

// CreateNatGateway handles the CreateNatGateway action.
func (s *Service) CreateNatGateway(w http.ResponseWriter, r *http.Request) {
	var req CreateNatGatewayRequest
	if !decodeEC2Request(w, r, &req) {
		return
	}

	if !requireEC2Parameter(w, req.SubnetID == "", "SubnetId") {
		return
	}

	natgw, err := s.storage.CreateNatGateway(r.Context(), &req)
	if err != nil {
		handleError(w, err)

		return
	}

	tags, ok := s.tagCreated(w, r, natgw.NatGatewayID, resourceTypeNatGateway)
	if !ok {
		return
	}

	natgw.Tags = mergeTags(natgw.Tags, tags)

	writeEC2XMLResponse(w, XMLCreateNatGatewayResponse{
		Xmlns:      ec2XMLNS,
		RequestID:  uuid.New().String(),
		NatGateway: convertToXMLNatGateway(natgw),
	})
}

// DescribeNatGateways handles the DescribeNatGateways action. It honours
// NatGatewayId.N, Filter.N, MaxResults and NextToken.
func (s *Service) DescribeNatGateways(w http.ResponseWriter, r *http.Request) {
	var req DescribeNatGatewaysRequest
	if !decodeEC2Request(w, r, &req) || !decodeEC2Form(w, r) {
		return
	}

	natgws, err := s.storage.DescribeNatGateways(r.Context(), req.NatGatewayIDs)
	if err != nil {
		handleError(w, err)

		return
	}

	natgws, next, err := describePage(natGatewayFilters, natgws,
		func(g *NatGateway) string { return g.NatGatewayID }, r.Form, maxPageResults)
	if err != nil {
		handleError(w, err)

		return
	}

	xmlNatgws := make([]XMLNatGateway, 0, len(natgws))
	for _, natgw := range natgws {
		xmlNatgws = append(xmlNatgws, convertToXMLNatGateway(natgw))
	}

	writeEC2XMLResponse(w, XMLDescribeNatGatewaysResponse{
		Xmlns:         ec2XMLNS,
		RequestID:     uuid.New().String(),
		NatGatewaySet: XMLNatGatewaySet{Items: xmlNatgws},
		NextToken:     next,
	})
}

// convertToXMLNatGateway converts a NatGateway to XMLNatGateway.
func convertToXMLNatGateway(natgw *NatGateway) XMLNatGateway {
	out := XMLNatGateway{
		NatGatewayID:     natgw.NatGatewayID,
		SubnetID:         natgw.SubnetID,
		VpcID:            natgw.VpcID,
		State:            natgw.State,
		ConnectivityType: natgw.ConnectivityType,
		TagSet:           convertToXMLTagSet(natgw.Tags),
	}

	if !natgw.DeleteTime.IsZero() {
		out.DeleteTime = formatEC2Time(natgw.DeleteTime)
	}

	if natgw.NetworkInterfaceID != "" {
		out.NatGatewayAddressSet.Items = []XMLNatGatewayAddress{{
			AllocationID:       natgw.AllocationID,
			AssociationID:      natgw.AssociationID,
			IsPrimary:          true,
			NetworkInterfaceID: natgw.NetworkInterfaceID,
			PrivateIP:          natgw.PrivateIPAddress,
			PublicIP:           natgw.PublicIP,
			Status:             natGatewayAddressStatusSucceeded,
		}}
	}

	return out
}
