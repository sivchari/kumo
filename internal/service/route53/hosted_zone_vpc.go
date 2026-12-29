package route53

import (
	"encoding/base64"
	"errors"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/sivchari/kumo/internal/service"
)

// The documented limits of a VPC.
const (
	maxVPCIDLength     = 1024
	maxVPCRegionLength = 64
)

// apiError is an error Route 53 answers with a code of its own.
type apiError struct {
	status  int
	code    string
	message string
}

func (e *apiError) Error() string {
	return e.code + ": " + e.message
}

// The errors of the VPC associations of hosted zones.
var (
	errPublicZoneVPC = &apiError{
		http.StatusBadRequest, "PublicZoneVPCAssociation",
		"Amazon Route 53 doesn't support associating a VPC with a public hosted zone.",
	}
	errVPCNotAssociated = &apiError{
		http.StatusNotFound, "VPCAssociationNotFound",
		"The specified VPC and hosted zone are not currently associated.",
	}
	errLastVPC = &apiError{
		http.StatusBadRequest, "LastVPCAssociation",
		"Amazon Route 53 doesn't support disassociating the last VPC from a hosted zone.",
	}
	errConflictingDomain = &apiError{
		http.StatusBadRequest, "ConflictingDomainExists",
		"The VPC is already associated with another hosted zone that has the same name.",
	}
)

// errCallerReferenceUsed refuses a second hosted zone for one CallerReference,
// which makes a retried CreateHostedZone safe.
var errCallerReferenceUsed = &apiError{
	http.StatusConflict, "HostedZoneAlreadyExists",
	"A hosted zone has already been created with the specified CallerReference.",
}

// writeZoneError writes the response of an error of a hosted zone operation.
func writeZoneError(w http.ResponseWriter, err error) {
	var apiErr *apiError

	switch {
	case errors.As(err, &apiErr):
		writeErrorResponse(w, apiErr.status, apiErr.code, apiErr.message)
	case errors.Is(err, ErrHostedZoneNotFound):
		writeErrorResponse(w, http.StatusNotFound, "NoSuchHostedZone", "Hosted zone not found")
	default:
		writeErrorResponse(w, http.StatusInternalServerError, "InternalError", err.Error())
	}
}

// validVPC reports whether a request names a VPC and its Region, and writes
// the refusal when it does not.
func validVPC(w http.ResponseWriter, vpc *VPC) bool {
	if vpc == nil || vpc.VPCID == "" || len(vpc.VPCID) > maxVPCIDLength ||
		vpc.VPCRegion == "" || len(vpc.VPCRegion) > maxVPCRegionLength {
		writeErrorResponse(w, http.StatusBadRequest, "InvalidInput", "A VPC needs a VPCId and a VPCRegion.")

		return false
	}

	return true
}

// delegationSetOf returns the delegation set of a zone, which a private zone
// does not have.
func delegationSetOf(zone *HostedZone) *DelegationSet {
	if zone.isPrivate() {
		return nil
	}

	set := defaultDelegationSet()

	return &set
}

// changeVPC reads the VPC of an association request, applies change to the
// zone and returns the ChangeInfo of it. A failure is written and reported as
// false.
func (s *Service) changeVPC(w http.ResponseWriter, r *http.Request, change func(zoneID string, vpc VPC) error) (ChangeInfo, bool) {
	var req HostedZoneVPCRequest
	if !readXMLBody(w, r, &req) || !validVPC(w, req.VPC) {
		return ChangeInfo{}, false
	}

	if err := change("/hostedzone/"+r.PathValue("id"), *req.VPC); err != nil {
		writeZoneError(w, err)

		return ChangeInfo{}, false
	}

	info, err := s.recordInSyncChange(req.Comment)
	if err != nil {
		writeZoneError(w, err)

		return ChangeInfo{}, false
	}

	return info, true
}

// AssociateVPCWithHostedZone handles the AssociateVPCWithHostedZone API.
func (s *Service) AssociateVPCWithHostedZone(w http.ResponseWriter, r *http.Request) {
	if info, ok := s.changeVPC(w, r, s.storage.AssociateVPC); ok {
		writeXMLResponse(w, http.StatusOK, AssociateVPCResponse{XMLNS: xmlns, ChangeInfo: info})
	}
}

// DisassociateVPCFromHostedZone handles the DisassociateVPCFromHostedZone API.
func (s *Service) DisassociateVPCFromHostedZone(w http.ResponseWriter, r *http.Request) {
	if info, ok := s.changeVPC(w, r, s.storage.DisassociateVPC); ok {
		writeXMLResponse(w, http.StatusOK, DisassociateVPCResponse{XMLNS: xmlns, ChangeInfo: info})
	}
}

// ListHostedZonesByVPC handles the ListHostedZonesByVPC API.
func (s *Service) ListHostedZonesByVPC(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	vpc := VPC{VPCID: query.Get("vpcid"), VPCRegion: query.Get("vpcregion")}

	if !validVPC(w, &vpc) {
		return
	}

	requested, ok := requestedMaxItems(w, query.Get("maxitems"), maxHostedZones)
	if !ok {
		return
	}

	from, ok := vpcPageStart(w, query.Get("nexttoken"))
	if !ok {
		return
	}

	zones, err := s.storage.ListHostedZones()
	if err != nil {
		writeZoneError(w, err)

		return
	}

	zones = slices.DeleteFunc(zones, func(zone *HostedZone) bool { return !slices.Contains(zone.VPCs, vpc) })
	sort.Slice(zones, func(i, j int) bool { return zones[i].ID < zones[j].ID })

	writeXMLResponse(w, http.StatusOK, zonesByVPCPage(zones, from, min(requested, maxHostedZones)))
}

// vpcPageStart returns the hosted zone ID a page of ListHostedZonesByVPC starts
// at, which is empty without a token. A token that names no hosted zone ID is
// refused and reported as false.
func vpcPageStart(w http.ResponseWriter, token string) (string, bool) {
	if token == "" {
		return "", true
	}

	id, err := base64.URLEncoding.DecodeString(token)
	if err != nil || !hostedZoneIDPattern.Match(id) {
		writeErrorResponse(w, http.StatusBadRequest, "InvalidPaginationToken", "The next token is not valid.")

		return "", false
	}

	return "/hostedzone/" + string(id), true
}

// zonesByVPCPage returns the page of zones sorted by ID that starts where from
// sorts, so that the zone it names may have been deleted.
func zonesByVPCPage(zones []*HostedZone, from string, size int) ListHostedZonesByVPCResponse {
	start := sort.Search(len(zones), func(i int) bool { return zones[i].ID >= from })
	end := min(start+size, len(zones))
	resp := ListHostedZonesByVPCResponse{XMLNS: xmlns, MaxItems: strconv.Itoa(size)}

	for _, zone := range zones[start:end] {
		resp.HostedZoneSummaries = append(resp.HostedZoneSummaries, HostedZoneSummary{
			HostedZoneID: strings.TrimPrefix(zone.ID, "/hostedzone/"),
			Name:         zone.Name,
			Owner:        HostedZoneOwner{OwningAccount: service.AccountID()},
		})
	}

	if end < len(zones) {
		resp.NextToken = base64.URLEncoding.EncodeToString([]byte(strings.TrimPrefix(zones[end].ID, "/hostedzone/")))
	}

	return resp
}
