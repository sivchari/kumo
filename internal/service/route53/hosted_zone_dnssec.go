package route53

import (
	"encoding/xml"
	"net/http"
)

// GetDNSSECResponse is the response of GetDNSSEC.
type GetDNSSECResponse struct {
	XMLName        xml.Name     `xml:"GetDNSSECResponse"`
	XMLNS          string       `xml:"xmlns,attr"`
	Status         DNSSECStatus `xml:"Status"`
	KeySigningKeys struct{}     `xml:"KeySigningKeys"`
}

// DNSSECStatus is the DNSSEC signing status of a hosted zone.
type DNSSECStatus struct {
	ServeSignature string `xml:"ServeSignature"`
}

// GetDNSSEC handles the GetDNSSEC API. No zone is signed, as kumo has no way
// to enable signing, and a private zone does not support it.
//
// The Terraform AWS provider calls it when it destroys a zone with
// force_destroy.
func (s *Service) GetDNSSEC(w http.ResponseWriter, r *http.Request) {
	zone, err := s.storage.GetHostedZone("/hostedzone/" + r.PathValue("id"))
	if err != nil {
		writeZoneError(w, err)

		return
	}

	if zone.isPrivate() {
		writeErrorResponse(w, http.StatusBadRequest, "InvalidArgument", "Operation is unsupported for private hosted zones.")

		return
	}

	writeXMLResponse(w, http.StatusOK, GetDNSSECResponse{
		XMLNS:  xmlns,
		Status: DNSSECStatus{ServeSignature: "NOT_SIGNING"},
	})
}
