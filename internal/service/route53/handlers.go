// Package route53 provides an implementation of AWS Route 53 service.
package route53

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// readXMLBody reads and XML-decodes the request body into v, writing an
// InvalidInput error response and returning false on failure.
func readXMLBody(w http.ResponseWriter, r *http.Request, v any) bool {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeErrorResponse(w, http.StatusBadRequest, "InvalidInput", "Failed to read request body")

		return false
	}

	if err := xml.Unmarshal(body, v); err != nil {
		writeErrorResponse(w, http.StatusBadRequest, "InvalidInput", "Failed to parse request body")

		return false
	}

	return true
}

// defaultDelegationSet returns the fixed name servers kumo reports for a zone.
func defaultDelegationSet() DelegationSet {
	return DelegationSet{
		NameServers: []string{
			"ns-1.kumo.local",
			"ns-2.kumo.local",
			"ns-3.kumo.local",
			"ns-4.kumo.local",
		},
	}
}

// recordInSyncChange creates an INSYNC ChangeInfo under a newly generated ID,
// persists it, and returns it.
func (s *Service) recordInSyncChange(comment string) (ChangeInfo, error) {
	ci := ChangeInfo{
		Status:      "INSYNC",
		SubmittedAt: time.Now().UTC().Format(time.RFC3339),
		Comment:     comment,
	}

	err := insertWithNewID(s.nextChangeID, ErrChangeAlreadyExists, func(id string) error {
		ci.ID = "/change/" + id

		return s.storage.PutChange(&ci)
	})
	if err != nil {
		return ChangeInfo{}, fmt.Errorf("put change: %w", err)
	}

	return ci, nil
}

// pageHostedZones returns the page [startIdx, startIdx+maxItems) of zones as
// values, the index just past the page (len(zones) when not truncated), and
// whether more zones remain.
func pageHostedZones(zones []*HostedZone, startIdx, maxItems int) ([]HostedZone, int, bool) {
	endIdx := startIdx + maxItems

	truncated := endIdx < len(zones)
	if !truncated {
		endIdx = len(zones)
	}

	page := make([]HostedZone, 0, endIdx-startIdx)
	for i := startIdx; i < endIdx; i++ {
		page = append(page, *zones[i])
	}

	return page, endIdx, truncated
}

// insertHostedZone stores zone under a newly generated ID, drawing another
// one while the generated ID is already taken.
func (s *Service) insertHostedZone(zone *HostedZone) error {
	return insertWithNewID(s.nextZoneID, ErrHostedZoneAlreadyExists, func(id string) error {
		zone.ID = "/hostedzone/" + id

		return s.storage.CreateHostedZone(zone)
	})
}

// CreateHostedZone handles the CreateHostedZone API.
func (s *Service) CreateHostedZone(w http.ResponseWriter, r *http.Request) {
	var req CreateHostedZoneRequest
	if !readXMLBody(w, r, &req) {
		return
	}

	if err := checkCreateRequest(&req); err != nil {
		writeZoneError(w, err)

		return
	}

	if req.VPC != nil && !validVPC(w, req.VPC) {
		return
	}

	if req.DelegationSetID != "" {
		refuseDelegationSet(w, req.DelegationSetID)

		return
	}

	zone := &HostedZone{
		Name:            normalizeDNSName(req.Name),
		CallerReference: req.CallerReference,
		Config:          req.config(),
	}

	if req.VPC != nil {
		zone.VPCs = []VPC{*req.VPC}
	}

	if err := s.insertHostedZone(zone); err != nil {
		writeZoneError(w, err)

		return
	}

	ci, err := s.recordInSyncChange("")
	if err != nil {
		writeErrorResponse(w, http.StatusInternalServerError, "InternalError", err.Error())

		return
	}

	resp := CreateHostedZoneResponse{
		XMLNS:         xmlns,
		HostedZone:    *zone,
		ChangeInfo:    ci,
		DelegationSet: delegationSetOf(zone),
		VPC:           req.VPC,
	}

	w.Header().Set("Location", zoneURL(r, zone.ID))
	writeXMLResponse(w, http.StatusCreated, resp)
}

// zoneURL returns the URL of the hosted zone of the ID on the server that r
// asked, so that following it does not leave kumo.
func zoneURL(r *http.Request, zoneID string) string {
	location := url.URL{Scheme: "http", Host: r.Host, Path: "/2013-04-01" + zoneID}
	if r.TLS != nil {
		location.Scheme = "https"
	}

	return location.String()
}

// GetHostedZone handles the GetHostedZone API.
func (s *Service) GetHostedZone(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeErrorResponse(w, http.StatusBadRequest, "InvalidInput", "Hosted zone ID is required")

		return
	}

	zoneID := "/hostedzone/" + id

	zone, err := s.storage.GetHostedZone(zoneID)
	if err != nil {
		if errors.Is(err, ErrHostedZoneNotFound) {
			writeErrorResponse(w, http.StatusNotFound, "NoSuchHostedZone", "Hosted zone not found")

			return
		}

		writeErrorResponse(w, http.StatusInternalServerError, "InternalError", err.Error())

		return
	}

	resp := GetHostedZoneResponse{
		XMLNS:         xmlns,
		HostedZone:    *zone,
		DelegationSet: delegationSetOf(zone),
	}

	if len(zone.VPCs) > 0 {
		resp.VPCs = &VPCList{VPC: zone.VPCs}
	}

	writeXMLResponse(w, http.StatusOK, resp)
}

// ListHostedZones handles the ListHostedZones API.
func (s *Service) ListHostedZones(w http.ResponseWriter, r *http.Request) {
	marker := r.URL.Query().Get("marker")
	if marker != "" && !hostedZoneIDPattern.MatchString(marker) {
		writeErrorResponse(w, http.StatusBadRequest, "InvalidInput", "The marker is not a hosted zone ID")

		return
	}

	requested, ok := requestedMaxItems(w, r.URL.Query().Get("maxitems"), maxHostedZones)
	if !ok {
		return
	}

	maxItems := min(requested, maxHostedZones)

	keep, ok := requestedZones(w, r.URL.Query())
	if !ok {
		return
	}

	zones, err := s.storage.ListHostedZones()
	if err != nil {
		writeErrorResponse(w, http.StatusInternalServerError, "InternalError", err.Error())

		return
	}

	zones = slices.DeleteFunc(zones, func(zone *HostedZone) bool { return !keep(zone) })

	sort.Slice(zones, func(i, j int) bool {
		return zones[i].ID < zones[j].ID
	})

	startIdx := 0

	if marker != "" {
		// The marker is the ID this page starts at. Its zone may have been
		// deleted since, so the page starts where the ID sorts.
		markerID := "/hostedzone/" + marker
		startIdx = sort.Search(len(zones), func(i int) bool { return zones[i].ID >= markerID })
	}

	hostedZones, endIdx, isTruncated := pageHostedZones(zones, startIdx, maxItems)

	resp := ListHostedZonesResponse{
		XMLNS:       xmlns,
		HostedZones: hostedZones,
		IsTruncated: isTruncated,
		MaxItems:    strconv.Itoa(maxItems),
	}

	if marker != "" {
		resp.Marker = marker
	}

	if isTruncated {
		resp.NextMarker = strings.TrimPrefix(zones[endIdx].ID, "/hostedzone/")
	}

	writeXMLResponse(w, http.StatusOK, resp)
}

// GetHostedZoneCount handles the GetHostedZoneCount API.
func (s *Service) GetHostedZoneCount(w http.ResponseWriter, _ *http.Request) {
	zones, err := s.storage.ListHostedZones()
	if err != nil {
		writeZoneError(w, err)

		return
	}

	writeXMLResponse(w, http.StatusOK, GetHostedZoneCountResponse{XMLNS: xmlns, HostedZoneCount: len(zones)})
}

// reversedDNSName returns the name with its labels reversed, for example
// "com.example.www." for "www.example.com.".
func reversedDNSName(name string) string {
	labels := strings.Split(strings.TrimSuffix(name, "."), ".")
	slices.Reverse(labels)

	return strings.Join(labels, ".") + "."
}

// byNameStartIndex returns the index of the first zone at or after dnsname. A
// hosted zone ID selects where to start among zones that have that name.
func byNameStartIndex(zones []*HostedZone, dnsname, hostedZoneID string) int {
	start := reversedDNSName(dnsname)

	for i, zone := range zones {
		name := reversedDNSName(zone.Name)
		if name > start {
			return i
		}

		if name == start && (hostedZoneID == "" || strings.TrimPrefix(zone.ID, "/hostedzone/") >= hostedZoneID) {
			return i
		}
	}

	return len(zones)
}

// ListHostedZonesByName handles the ListHostedZonesByName API. Hosted zones
// are ordered by name with the labels reversed (matching the AWS contract used
// by data sources such as aws_route53_zone), and zones that share a name by
// zone ID. The dnsname query parameter, when supplied, filters to zones that
// sort at or after dnsname in that order; an exact-match dnsname yields a
// response that starts with that zone.
func (s *Service) ListHostedZonesByName(w http.ResponseWriter, r *http.Request) {
	dnsname := normalizeDNSName(r.URL.Query().Get("dnsname"))
	hostedZoneID := r.URL.Query().Get("hostedzoneid")
	// The ID only picks among the zones that have the dnsname.
	if hostedZoneID != "" && dnsname == "" {
		writeErrorResponse(w, http.StatusBadRequest, "InvalidInput", "Specifying hostedzoneid without specifying dnsname is not allowed")

		return
	}

	requested, ok := requestedMaxItems(w, r.URL.Query().Get("maxitems"), maxHostedZones)
	if !ok {
		return
	}

	maxItems := min(requested, maxHostedZones)

	zones, err := s.storage.ListHostedZones()
	if err != nil {
		writeErrorResponse(w, http.StatusInternalServerError, "InternalError", err.Error())

		return
	}

	// Route 53 orders by name with the labels reversed, and zones that share a
	// name need a fixed order so that paging can resume between them.
	sort.Slice(zones, func(i, j int) bool {
		left, right := reversedDNSName(zones[i].Name), reversedDNSName(zones[j].Name)
		if left != right {
			return left < right
		}

		return zones[i].ID < zones[j].ID
	})

	startIdx := 0

	if dnsname != "" {
		startIdx = byNameStartIndex(zones, dnsname, hostedZoneID)
	}

	hostedZones, endIdx, isTruncated := pageHostedZones(zones, startIdx, maxItems)

	resp := ListHostedZonesByNameResponse{
		XMLNS:        xmlns,
		HostedZones:  hostedZones,
		DNSName:      dnsname,
		HostedZoneID: hostedZoneID,
		IsTruncated:  isTruncated,
		MaxItems:     strconv.Itoa(maxItems),
	}

	if isTruncated {
		resp.NextDNSName = zones[endIdx].Name
		resp.NextHostedZoneID = strings.TrimPrefix(zones[endIdx].ID, "/hostedzone/")
	}

	writeXMLResponse(w, http.StatusOK, resp)
}

// normalizeDNSName returns the canonical form of a hosted zone name: the form
// CreateHostedZone stores and ListHostedZonesByName compares the dnsname
// query against. Route 53 treats a name with and without the trailing dot as
// identical and returns it with the dot, and it stores alphabetic characters
// as lowercase letters (a-z) regardless of how they are specified. The name
// is handled as bytes: ASCII A-Z is folded to a-z and every other byte,
// including non-ASCII and invalid UTF-8, is kept as sent.
func normalizeDNSName(name string) string {
	if name == "" {
		return ""
	}

	b := []byte(name)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + ('a' - 'A')
		}
	}

	if b[len(b)-1] != '.' {
		b = append(b, '.')
	}

	return string(b)
}

// DeleteHostedZone handles the DeleteHostedZone API.
func (s *Service) DeleteHostedZone(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeErrorResponse(w, http.StatusBadRequest, "InvalidInput", "Hosted zone ID is required")

		return
	}

	zoneID := "/hostedzone/" + id

	if err := s.storage.DeleteHostedZone(zoneID); err != nil {
		if errors.Is(err, ErrHostedZoneNotFound) {
			writeErrorResponse(w, http.StatusNotFound, "NoSuchHostedZone", "Hosted zone not found")

			return
		}

		if errors.Is(err, ErrHostedZoneNotEmpty) {
			writeErrorResponse(w, http.StatusBadRequest, "HostedZoneNotEmpty", "Hosted zone is not empty")

			return
		}

		writeErrorResponse(w, http.StatusInternalServerError, "InternalError", err.Error())

		return
	}

	ci, err := s.recordInSyncChange("")
	if err != nil {
		writeErrorResponse(w, http.StatusInternalServerError, "InternalError", err.Error())

		return
	}

	resp := DeleteHostedZoneResponse{
		XMLNS:      xmlns,
		ChangeInfo: ci,
	}

	writeXMLResponse(w, http.StatusOK, resp)
}

// errCodeInvalidChangeBatch is the code Route 53 returns for a change batch it
// cannot apply, such as a CREATE of a record set that already exists.
const errCodeInvalidChangeBatch = "InvalidChangeBatch"

// changeRecordSetsErrors maps storage sentinels from ChangeRecordSets to their
// HTTP error response, checked in order.
var changeRecordSetsErrors = []struct {
	err     error
	status  int
	code    string
	message string
}{
	{ErrHostedZoneNotFound, http.StatusNotFound, "NoSuchHostedZone", "Hosted zone not found"},
	{ErrRecordSetAlreadyExists, http.StatusBadRequest, errCodeInvalidChangeBatch, "Tried to create a resource record set that already exists"},
	{ErrRecordSetNotFound, http.StatusBadRequest, errCodeInvalidChangeBatch, "Resource record not found"},
	{ErrInvalidInput, http.StatusBadRequest, "InvalidInput", "Invalid change action"},
	// The API reference does not give these two messages; they are the ones
	// users of AWS report.
	{ErrApexNSRequired, http.StatusBadRequest, errCodeInvalidChangeBatch, "A HostedZone must contain at least one NS record for the zone itself."},
	{ErrApexSOARequired, http.StatusBadRequest, errCodeInvalidChangeBatch, "A HostedZone must contain exactly one SOA record."},
}

// writeChangeRecordSetsError maps a ChangeRecordSets error to its response,
// falling back to InternalError for an unrecognized error.
func writeChangeRecordSetsError(w http.ResponseWriter, err error) {
	var apiErr *apiError
	if errors.As(err, &apiErr) {
		writeErrorResponse(w, apiErr.status, apiErr.code, apiErr.message)

		return
	}

	for _, m := range changeRecordSetsErrors {
		if errors.Is(err, m.err) {
			writeErrorResponse(w, m.status, m.code, m.message)

			return
		}
	}

	writeErrorResponse(w, http.StatusInternalServerError, "InternalError", err.Error())
}

// unlistedTypeToStore returns the Type of the first CREATE or UPSERT change
// whose record set type is not one of rrTypes, the valid values the API
// reference lists for ResourceRecordSet.Type. DELETE is not checked, so that
// a record set stored with an unlisted type can still be deleted, and its
// hosted zone with it.
func unlistedTypeToStore(changes []Change) (string, bool) {
	for i := range changes {
		if action := changes[i].Action; action != actionCreate && action != actionUpsert {
			continue
		}

		if recordType := changes[i].ResourceRecordSet.Type; !isRRType(recordType) {
			return recordType, true
		}
	}

	return "", false
}

// ChangeResourceRecordSets handles the ChangeResourceRecordSets API.
func (s *Service) ChangeResourceRecordSets(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeErrorResponse(w, http.StatusBadRequest, "InvalidInput", "Hosted zone ID is required")

		return
	}

	var req ChangeResourceRecordSetsRequest
	if !readXMLBody(w, r, &req) {
		return
	}

	if len(req.ChangeBatch.Changes) == 0 {
		writeErrorResponse(w, http.StatusBadRequest, "InvalidInput", "At least one change is required")

		return
	}

	zoneID := "/hostedzone/" + id

	if recordType, ok := unlistedTypeToStore(req.ChangeBatch.Changes); ok {
		writeErrorResponse(w, http.StatusBadRequest, "InvalidInput", "Invalid value for Type: "+recordType)

		return
	}

	if err := s.storage.ChangeRecordSets(zoneID, req.ChangeBatch.Changes); err != nil {
		writeChangeRecordSetsError(w, err)

		return
	}

	ci, err := s.recordInSyncChange(req.ChangeBatch.Comment)
	if err != nil {
		writeErrorResponse(w, http.StatusInternalServerError, "InternalError", err.Error())

		return
	}

	resp := ChangeResourceRecordSetsResponse{
		XMLNS:      xmlns,
		ChangeInfo: ci,
	}

	writeXMLResponse(w, http.StatusOK, resp)
}

// ListResourceRecordSets handles the ListResourceRecordSets API.
func (s *Service) ListResourceRecordSets(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeErrorResponse(w, http.StatusBadRequest, "InvalidInput", "Hosted zone ID is required")

		return
	}

	query := r.URL.Query()
	startName := query.Get("name")
	startType := query.Get("type")

	if startType != "" && startName == "" {
		writeErrorResponse(w, http.StatusBadRequest, "InvalidInput", "Specifying type without specifying name is not allowed")

		return
	}

	start := newListStart(startName, startType, query.Get("identifier"))

	// MaxItems echoes what was asked for, while a page stops at the limit.
	maxItems, ok := requestedMaxItems(w, query.Get("maxitems"), maxListRecordSets)
	if !ok {
		return
	}

	records, err := s.storage.GetRecordSets("/hostedzone/" + id)
	if err != nil {
		if errors.Is(err, ErrHostedZoneNotFound) {
			writeErrorResponse(w, http.StatusNotFound, "NoSuchHostedZone", "Hosted zone not found")

			return
		}

		writeErrorResponse(w, http.StatusInternalServerError, "InternalError", err.Error())

		return
	}

	if startType != "" && !isListableType(startType, records) {
		writeErrorResponse(w, http.StatusBadRequest, "InvalidInput", "Invalid value for type: "+startType)

		return
	}

	page, next, isTruncated := pageRecordSets(records, &start, min(maxItems, maxListRecordSets))

	resp := ListResourceRecordSetsResponse{
		XMLNS:              xmlns,
		ResourceRecordSets: page,
		IsTruncated:        isTruncated,
		MaxItems:           strconv.Itoa(maxItems),
	}

	if isTruncated {
		resp.NextRecordName = next.Name
		resp.NextRecordType = next.Type
		resp.NextRecordIdentifier = next.SetIdentifier
	}

	writeXMLResponse(w, http.StatusOK, resp)
}

// GetChange handles the GetChange API.
func (s *Service) GetChange(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeErrorResponse(w, http.StatusBadRequest, "InvalidInput", "Change ID is required")

		return
	}

	change, err := s.storage.GetChange(id)
	if err != nil {
		if errors.Is(err, ErrChangeNotFound) {
			writeErrorResponse(w, http.StatusNotFound, "NoSuchChange", "Change not found")

			return
		}

		writeErrorResponse(w, http.StatusInternalServerError, "InternalError", err.Error())

		return
	}

	resp := GetChangeResponse{XMLNS: xmlns, ChangeInfo: *change}
	writeXMLResponse(w, http.StatusOK, resp)
}

// ListTagsForResource handles the ListTagsForResource API.
func (s *Service) ListTagsForResource(w http.ResponseWriter, r *http.Request) {
	resourceType := r.PathValue("type")
	resourceID := r.PathValue("id")

	if resourceType == "" || resourceID == "" {
		writeErrorResponse(w, http.StatusBadRequest, "InvalidInput", "Resource type and ID are required")

		return
	}

	tags, err := s.storage.ListTagsForResource(resourceType, resourceID)
	if err != nil {
		writeZoneError(w, err)

		return
	}

	writeXMLResponse(w, http.StatusOK, ListTagsForResourceXMLResponse{
		XMLNS: xmlns,
		ResourceTagSet: ResourceTagSet{
			ResourceType: resourceType,
			ResourceID:   resourceID,
			Tags:         TagList{Tag: tags},
		},
	})
}

// ChangeTagsForResource handles the ChangeTagsForResource API.
func (s *Service) ChangeTagsForResource(w http.ResponseWriter, r *http.Request) {
	resourceType := r.PathValue("type")
	resourceID := r.PathValue("id")

	if resourceType == "" || resourceID == "" {
		writeErrorResponse(w, http.StatusBadRequest, "InvalidInput", "Resource type and ID are required")

		return
	}

	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeErrorResponse(w, http.StatusBadRequest, "InvalidInput", "Failed to read request body")

		return
	}

	var req ChangeTagsForResourceRequest
	if err := xml.Unmarshal(body, &req); err != nil {
		writeErrorResponse(w, http.StatusBadRequest, "InvalidInput", "Failed to parse request body")

		return
	}

	var addTags []Tag
	if req.AddTags != nil {
		addTags = req.AddTags.Tags
	}

	if len(addTags) > maxTags || len(req.RemoveTagKeys) > maxTags {
		writeZoneError(w, invalidInput("A request cannot add or remove more than %d tags", maxTags))

		return
	}

	if err := s.storage.ChangeTagsForResource(resourceType, resourceID, addTags, req.RemoveTagKeys); err != nil {
		writeZoneError(w, err)

		return
	}

	writeXMLResponse(w, http.StatusOK, ChangeTagsForResourceXMLResponse{
		XMLNS: xmlns,
	})
}

// writeXMLResponse writes an XML response.
func writeXMLResponse(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/xml")
	w.Header().Set("x-amzn-RequestID", uuid.New().String())
	w.WriteHeader(status)
	_, _ = io.WriteString(w, xml.Header)
	_ = xml.NewEncoder(w).Encode(v)
}

// writeErrorResponse writes an error response.
func writeErrorResponse(w http.ResponseWriter, status int, code, message string) {
	resp := ErrorResponse{
		XMLNS: xmlns,
		Error: Error{
			Type:    "Sender",
			Code:    code,
			Message: message,
		},
		RequestID: uuid.New().String(),
	}

	w.Header().Set("Content-Type", "application/xml")
	w.Header().Set("x-amzn-RequestID", resp.RequestID)
	w.WriteHeader(status)
	_, _ = io.WriteString(w, xml.Header)
	_ = xml.NewEncoder(w).Encode(resp)
}
