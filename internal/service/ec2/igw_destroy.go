package ec2

import (
	"net/http"

	"github.com/google/uuid"
)

// DetachInternetGateway handles the DetachInternetGateway action.
//
// terraform-provider-aws calls this during destroy of aws_internet_gateway,
// after which it issues DeleteInternetGateway. Without this handler the
// destroy fails with InvalidAction and the IGW leaks in kumo.
func (s *Service) DetachInternetGateway(w http.ResponseWriter, r *http.Request) {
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

	if err := s.storage.DetachInternetGateway(r.Context(), req.InternetGatewayID, req.VpcID); err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, XMLDetachInternetGatewayResponse{
		Xmlns:     ec2XMLNS,
		RequestID: uuid.New().String(),
		Return:    true,
	})
}

// DeleteInternetGateway handles the DeleteInternetGateway action.
func (s *Service) DeleteInternetGateway(w http.ResponseWriter, r *http.Request) {
	var req DeleteInternetGatewayRequest
	if !decodeEC2Request(w, r, &req) {
		return
	}

	if !requireEC2Parameter(w, req.InternetGatewayID == "", "InternetGatewayId") {
		return
	}

	if err := s.storage.DeleteInternetGateway(r.Context(), req.InternetGatewayID); err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, XMLDeleteInternetGatewayResponse{
		Xmlns:     ec2XMLNS,
		RequestID: uuid.New().String(),
		Return:    true,
	})
}
