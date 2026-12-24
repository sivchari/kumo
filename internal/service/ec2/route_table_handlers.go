package ec2

import (
	"encoding/xml"
	"net/http"

	"github.com/google/uuid"
)

// associationStateAssociated is the state of a route table association, which
// takes effect immediately.
const associationStateAssociated = "associated"

// ReplaceRouteRequest represents a ReplaceRoute request.
type ReplaceRouteRequest struct {
	RouteTableID         string
	DestinationCidrBlock string
	Target               RouteTarget
	// LocalTarget resets the local route to its default target.
	LocalTarget bool
}

// XMLRouteTableReturnResponse is the XML response of the route table actions
// that report only their success.
type XMLRouteTableReturnResponse struct {
	XMLName   xml.Name
	Xmlns     string `xml:"xmlns,attr"`
	RequestID string `xml:"requestId"`
	Return    bool   `xml:"return"`
}

// XMLRouteTableAssociationState represents the state of a route table
// association.
type XMLRouteTableAssociationState struct {
	State string `xml:"state"`
}

// XMLReplaceRouteTableAssociationResponse is the XML response for
// ReplaceRouteTableAssociation.
type XMLReplaceRouteTableAssociationResponse struct {
	XMLName          xml.Name                      `xml:"ReplaceRouteTableAssociationResponse"`
	Xmlns            string                        `xml:"xmlns,attr"`
	RequestID        string                        `xml:"requestId"`
	NewAssociationID string                        `xml:"newAssociationId"`
	AssociationState XMLRouteTableAssociationState `xml:"associationState"`
}

// routeTableHandlers returns the handlers of the actions that change or delete
// route tables.
func (s *Service) routeTableHandlers() map[string]func(http.ResponseWriter, *http.Request) {
	return map[string]func(http.ResponseWriter, *http.Request){
		"DeleteRouteTable":             s.DeleteRouteTable,
		"DeleteRoute":                  s.DeleteRoute,
		"ReplaceRoute":                 s.ReplaceRoute,
		"DisassociateRouteTable":       s.DisassociateRouteTable,
		"ReplaceRouteTableAssociation": s.ReplaceRouteTableAssociation,
	}
}

// requireOneRouteTarget writes the error of a request that does not name
// exactly one route target, and returns false for it.
func requireOneRouteTarget(w http.ResponseWriter, targets int) bool {
	if targets == 1 {
		return true
	}

	writeError(w, errCodeInvalidParameterCombination,
		"The request must contain exactly one route target", http.StatusBadRequest)

	return false
}

// writeRouteTableReturn writes the success response of the action.
func writeRouteTableReturn(w http.ResponseWriter, action string) {
	writeEC2XMLResponse(w, XMLRouteTableReturnResponse{
		XMLName:   xml.Name{Local: action + "Response"},
		Xmlns:     ec2XMLNS,
		RequestID: uuid.New().String(),
		Return:    true,
	})
}

// DeleteRouteTable handles the DeleteRouteTable action. DryRun is not
// supported.
func (s *Service) DeleteRouteTable(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	id := r.Form.Get("RouteTableId")
	if !requireEC2Parameter(w, id == "", "RouteTableId") {
		return
	}

	if err := s.storage.DeleteRouteTable(r.Context(), id); err != nil {
		handleError(w, err)

		return
	}

	writeRouteTableReturn(w, "DeleteRouteTable")
}

// DeleteRoute handles the DeleteRoute action. Only IPv4 destinations are
// supported.
func (s *Service) DeleteRoute(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	id, destination := r.Form.Get("RouteTableId"), r.Form.Get("DestinationCidrBlock")
	if !requireEC2Parameter(w, id == "", "RouteTableId") ||
		!requireEC2Parameter(w, destination == "", "DestinationCidrBlock") {
		return
	}

	if err := s.storage.DeleteRoute(r.Context(), id, destination); err != nil {
		handleError(w, err)

		return
	}

	writeRouteTableReturn(w, "DeleteRoute")
}

// ReplaceRoute handles the ReplaceRoute action. It takes an IPv4 destination
// and either one target or LocalTarget.
func (s *Service) ReplaceRoute(w http.ResponseWriter, r *http.Request) {
	var params RouteTargetParameters
	if !decodeEC2Request(w, r, &params) || !decodeEC2Form(w, r) {
		return
	}

	req := ReplaceRouteRequest{
		RouteTableID:         r.Form.Get("RouteTableId"),
		DestinationCidrBlock: r.Form.Get("DestinationCidrBlock"),
		Target:               params.target(),
		LocalTarget:          r.Form.Get("LocalTarget") == valueTrue,
	}

	if !requireEC2Parameter(w, req.RouteTableID == "", "RouteTableId") ||
		!requireEC2Parameter(w, req.DestinationCidrBlock == "", "DestinationCidrBlock") {
		return
	}

	targets := params.count()
	if req.LocalTarget {
		targets++
	}

	if !requireOneRouteTarget(w, targets) {
		return
	}

	if err := s.storage.ReplaceRoute(r.Context(), &req); err != nil {
		handleError(w, err)

		return
	}

	writeRouteTableReturn(w, "ReplaceRoute")
}

// DisassociateRouteTable handles the DisassociateRouteTable action.
func (s *Service) DisassociateRouteTable(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	id := r.Form.Get("AssociationId")
	if !requireEC2Parameter(w, id == "", "AssociationId") {
		return
	}

	if err := s.storage.DisassociateRouteTable(r.Context(), id); err != nil {
		handleError(w, err)

		return
	}

	writeRouteTableReturn(w, "DisassociateRouteTable")
}

// ReplaceRouteTableAssociation handles the ReplaceRouteTableAssociation action.
func (s *Service) ReplaceRouteTableAssociation(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	associationID, routeTableID := r.Form.Get("AssociationId"), r.Form.Get("RouteTableId")
	if !requireEC2Parameter(w, associationID == "", "AssociationId") ||
		!requireEC2Parameter(w, routeTableID == "", "RouteTableId") {
		return
	}

	newID, err := s.storage.ReplaceRouteTableAssociation(r.Context(), associationID, routeTableID)
	if err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, XMLReplaceRouteTableAssociationResponse{
		Xmlns:            ec2XMLNS,
		RequestID:        uuid.New().String(),
		NewAssociationID: newID,
		AssociationState: XMLRouteTableAssociationState{State: associationStateAssociated},
	})
}
