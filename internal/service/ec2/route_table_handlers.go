package ec2

import (
	"encoding/xml"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"strings"

	"github.com/google/uuid"
)

const (
	// associationStateAssociated is the state of a route table association,
	// which takes effect immediately.
	associationStateAssociated = "associated"

	// The parameters that name the destination of a route.
	destinationCIDRParameter       = "DestinationCidrBlock"
	destinationIPv6CIDRParameter   = "DestinationIpv6CidrBlock"
	destinationPrefixListParameter = "DestinationPrefixListId"
)

// ReplaceRouteRequest represents a ReplaceRoute request.
type ReplaceRouteRequest struct {
	RouteTableID string
	// DestinationCidrBlock holds the IPv6 CIDR block or the prefix list ID
	// when the request names one of those.
	DestinationCidrBlock string
	Target               RouteTarget
	// LocalTarget resets the local route to its default target.
	LocalTarget bool
}

// XMLActionReturnResponse is the XML response of the actions that report only
// their success. XMLName names it after the action.
type XMLActionReturnResponse struct {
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

// writeActionReturn writes the success response of the action.
func writeActionReturn(w http.ResponseWriter, action string) {
	writeEC2XMLResponse(w, XMLActionReturnResponse{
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

	writeActionReturn(w, "DeleteRouteTable")
}

// DeleteRoute handles the DeleteRoute action. The destination is an IPv4 or
// IPv6 CIDR block or a prefix list ID.
func (s *Service) DeleteRoute(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	id := r.Form.Get("RouteTableId")
	if !requireEC2Parameter(w, id == "", "RouteTableId") {
		return
	}

	destination, ok := routeDestination(w, r.Form)
	if !ok {
		return
	}

	if err := s.storage.DeleteRoute(r.Context(), id, destination); err != nil {
		handleError(w, err)

		return
	}

	writeActionReturn(w, "DeleteRoute")
}

// routeDestination returns the destination that names a route: its IPv4 or IPv6
// CIDR block in canonical form, or its prefix list ID. It writes the error and
// returns false unless the form has exactly one of them, valid for its
// parameter.
func routeDestination(w http.ResponseWriter, form url.Values) (string, bool) {
	var given []string

	for _, name := range []string{destinationCIDRParameter, destinationIPv6CIDRParameter, destinationPrefixListParameter} {
		if form.Get(name) != "" {
			given = append(given, name)
		}
	}

	if len(given) == 0 {
		return "", requireEC2Parameter(w, true, destinationCIDRParameter)
	}

	if len(given) > 1 {
		writeError(w, errCodeInvalidParameterCombination,
			given[0]+" cannot be specified together with "+given[1], http.StatusBadRequest)

		return "", false
	}

	name, destination := given[0], form.Get(given[0])

	if name == destinationPrefixListParameter {
		// A block given as a prefix list ID would name the route of that block.
		if !strings.HasPrefix(destination, prefixListIDPrefix) {
			writeError(w, errCodeInvalidPrefixListIDMalformed,
				fmt.Sprintf("Invalid id: %q (expecting \"%s...\")", destination, prefixListIDPrefix), http.StatusBadRequest)

			return "", false
		}

		return destination, true
	}

	prefix, err := netip.ParsePrefix(destination)
	if err != nil || prefix.Addr().Is6() != (name == destinationIPv6CIDRParameter) {
		writeError(w, errInvalidParameter,
			fmt.Sprintf("Value (%s) for parameter %s is invalid.", destination, strings.ToLower(name[:1])+name[1:]),
			http.StatusBadRequest)

		return "", false
	}

	return prefix.Masked().String(), true
}

// ReplaceRoute handles the ReplaceRoute action. It takes a destination as
// DeleteRoute does, and either one target or LocalTarget.
func (s *Service) ReplaceRoute(w http.ResponseWriter, r *http.Request) {
	var params RouteTargetParameters
	if !decodeEC2Request(w, r, &params) || !decodeEC2Form(w, r) {
		return
	}

	req := ReplaceRouteRequest{
		RouteTableID: r.Form.Get("RouteTableId"),
		Target:       params.target(),
		LocalTarget:  r.Form.Get("LocalTarget") == valueTrue,
	}

	if !requireEC2Parameter(w, req.RouteTableID == "", "RouteTableId") {
		return
	}

	destination, ok := routeDestination(w, r.Form)
	if !ok {
		return
	}

	req.DestinationCidrBlock = destination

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

	writeActionReturn(w, "ReplaceRoute")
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

	writeActionReturn(w, "DisassociateRouteTable")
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
