package ec2

import (
	"context"
	"encoding/xml"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"
)

const (
	// DescribeInstanceCreditSpecifications pages hold between 5 and 1000
	// instances.
	minCreditSpecificationsMaxResults = 5
	maxCreditSpecificationsMaxResults = 1000

	errCodeCreditSpecificationNotSupported = "InstanceCreditSpecification.NotSupported"
)

// InstanceMonitoring is the monitoring state MonitorInstances reports.
type InstanceMonitoring struct {
	InstanceID string
	State      string
}

// InstanceCreditSpecification is the credit option of a burstable instance.
type InstanceCreditSpecification struct {
	InstanceID string
	CPUCredits string
}

// CreditSpecificationFailure is an instance whose credit option a
// ModifyInstanceCreditSpecification request could not change.
type CreditSpecificationFailure struct {
	InstanceID string
	Code       string
	Message    string
}

// XMLMonitorInstancesResponse is the XML response for MonitorInstances.
type XMLMonitorInstancesResponse struct {
	XMLName      xml.Name               `xml:"MonitorInstancesResponse"`
	Xmlns        string                 `xml:"xmlns,attr"`
	RequestID    string                 `xml:"requestId"`
	InstancesSet XMLInstanceMonitorList `xml:"instancesSet"`
}

// XMLUnmonitorInstancesResponse is the XML response for UnmonitorInstances.
type XMLUnmonitorInstancesResponse struct {
	XMLName      xml.Name               `xml:"UnmonitorInstancesResponse"`
	Xmlns        string                 `xml:"xmlns,attr"`
	RequestID    string                 `xml:"requestId"`
	InstancesSet XMLInstanceMonitorList `xml:"instancesSet"`
}

// XMLInstanceMonitorList wraps the monitoring members.
type XMLInstanceMonitorList struct {
	Items []XMLInstanceMonitoring `xml:"item"`
}

// XMLInstanceMonitoring is the monitoring state of one instance.
type XMLInstanceMonitoring struct {
	InstanceID string     `xml:"instanceId"`
	Monitoring XMLMonitor `xml:"monitoring"`
}

// XMLDescribeInstanceCreditSpecificationsResponse is the XML response for
// DescribeInstanceCreditSpecifications.
type XMLDescribeInstanceCreditSpecificationsResponse struct {
	XMLName                        xml.Name                 `xml:"DescribeInstanceCreditSpecificationsResponse"`
	Xmlns                          string                   `xml:"xmlns,attr"`
	RequestID                      string                   `xml:"requestId"`
	InstanceCreditSpecificationSet XMLInstanceCreditSpecSet `xml:"instanceCreditSpecificationSet"`
	NextToken                      string                   `xml:"nextToken,omitempty"`
}

// XMLInstanceCreditSpecSet wraps the credit specification members.
type XMLInstanceCreditSpecSet struct {
	Items []XMLInstanceCreditSpec `xml:"item"`
}

// XMLInstanceCreditSpec is the credit option of one instance.
type XMLInstanceCreditSpec struct {
	InstanceID string `xml:"instanceId"`
	CPUCredits string `xml:"cpuCredits"`
}

// XMLModifyInstanceCreditSpecificationResponse is the XML response for
// ModifyInstanceCreditSpecification.
type XMLModifyInstanceCreditSpecificationResponse struct {
	XMLName      xml.Name                 `xml:"ModifyInstanceCreditSpecificationResponse"`
	Xmlns        string                   `xml:"xmlns,attr"`
	RequestID    string                   `xml:"requestId"`
	Successful   XMLSuccessfulCreditSet   `xml:"successfulInstanceCreditSpecificationSet"`
	Unsuccessful XMLUnsuccessfulCreditSet `xml:"unsuccessfulInstanceCreditSpecificationSet"`
}

// XMLSuccessfulCreditSet wraps the instances whose credit option changed.
type XMLSuccessfulCreditSet struct {
	Items []XMLSuccessfulCredit `xml:"item"`
}

// XMLSuccessfulCredit is an instance whose credit option changed.
type XMLSuccessfulCredit struct {
	InstanceID string `xml:"instanceId"`
}

// XMLUnsuccessfulCreditSet wraps the instances whose credit option did not change.
type XMLUnsuccessfulCreditSet struct {
	Items []XMLUnsuccessfulCredit `xml:"item"`
}

// XMLUnsuccessfulCredit is an instance whose credit option did not change.
type XMLUnsuccessfulCredit struct {
	InstanceID string                 `xml:"instanceId"`
	Error      XMLUnsuccessfulCredErr `xml:"error"`
}

// XMLUnsuccessfulCredErr is why a credit option did not change.
type XMLUnsuccessfulCredErr struct {
	Code    string `xml:"code"`
	Message string `xml:"message"`
}

// XMLModifyInstanceMetadataOptionsResponse is the XML response for
// ModifyInstanceMetadataOptions.
type XMLModifyInstanceMetadataOptionsResponse struct {
	XMLName         xml.Name           `xml:"ModifyInstanceMetadataOptionsResponse"`
	Xmlns           string             `xml:"xmlns,attr"`
	RequestID       string             `xml:"requestId"`
	InstanceID      string             `xml:"instanceId"`
	MetadataOptions XMLMetadataOptions `xml:"instanceMetadataOptions"`
}

// MonitorInstances turns detailed monitoring of the instances on or off. The
// state returned is the transient one AWS answers with; the instance reads
// as enabled or disabled from then on. Nothing changes unless every instance
// can be monitored.
func (m *MemoryStorage) MonitorInstances(_ context.Context, instanceIDs []string, enable bool) ([]InstanceMonitoring, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	for _, id := range instanceIDs {
		inst, ok := m.Instances[id]
		if !ok {
			return nil, instanceNotFound(id)
		}

		if inst.State.Code == InstanceStateTerminated || inst.State.Code == InstanceStateShuttingDown {
			return nil, instanceStateError(id, "monitored")
		}
	}

	state := monitoringDisabling
	if enable {
		state = monitoringPending
	}

	out := make([]InstanceMonitoring, 0, len(instanceIDs))

	for _, id := range instanceIDs {
		m.Instances[id].MonitoringEnabled = enable

		out = append(out, InstanceMonitoring{InstanceID: id, State: state})
	}

	m.saveLocked()

	return out, nil
}

// DescribeInstanceCreditSpecifications returns the credit option of the named
// burstable instances, or of the instances running unlimited when none is
// named, in instance ID order.
func (m *MemoryStorage) DescribeInstanceCreditSpecifications(_ context.Context, instanceIDs []string) ([]InstanceCreditSpecification, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	for _, id := range instanceIDs {
		inst, ok := m.Instances[id]
		if !ok {
			return nil, instanceNotFound(id)
		}

		if m.instanceViewLocked(inst).CPUCredits == "" {
			return nil, creditNotSupported(id)
		}
	}

	out := make([]InstanceCreditSpecification, 0, len(m.Instances))

	for id, inst := range m.Instances {
		view := m.instanceViewLocked(inst)

		switch {
		case len(instanceIDs) > 0:
			if !slices.Contains(instanceIDs, id) {
				continue
			}
		case view.CPUCredits != cpuCreditsUnlimited || inst.State.Code == InstanceStateTerminated:
			continue
		}

		out = append(out, InstanceCreditSpecification{InstanceID: id, CPUCredits: view.CPUCredits})
	}

	slices.SortFunc(out, func(a, b InstanceCreditSpecification) int {
		return strings.Compare(a.InstanceID, b.InstanceID)
	})

	return out, nil
}

func creditNotSupported(id string) *Error {
	return &Error{
		Code:    errCodeCreditSpecificationNotSupported,
		Message: fmt.Sprintf("The instance '%s' is not a burstable performance instance and has no credit specification.", id),
	}
}

// creditUpdateErrorLocked returns why the instance cannot take a credit option,
// or nil when it can. The caller must hold the lock.
func (m *MemoryStorage) creditUpdateErrorLocked(id string) *Error {
	inst, ok := m.Instances[id]

	switch {
	case !ok:
		return &Error{Code: errCodeInvalidInstanceIDNotFound, Message: fmt.Sprintf("The instance ID '%s' does not exist", id)}
	case inst.State.Code == InstanceStateTerminated || inst.State.Code == InstanceStateShuttingDown:
		return &Error{
			Code:    errCodeIncorrectInstanceState,
			Message: fmt.Sprintf("The instance '%s' is not in a state from which it can be modified.", id),
		}
	case m.instanceViewLocked(inst).CPUCredits == "":
		return creditNotSupported(id)
	}

	return nil
}

// ModifyInstanceCreditSpecification sets the credit option of burstable
// instances. An instance that cannot take it is reported in the failures, the
// others change.
func (m *MemoryStorage) ModifyInstanceCreditSpecification(_ context.Context, updates []InstanceCreditSpecification) ([]string, []CreditSpecificationFailure) {
	m.mu.Lock()
	defer m.mu.Unlock()

	var (
		changed  []string
		failures []CreditSpecificationFailure
	)

	for _, u := range updates {
		if err := m.creditUpdateErrorLocked(u.InstanceID); err != nil {
			failures = append(failures, CreditSpecificationFailure{InstanceID: u.InstanceID, Code: err.Code, Message: err.Message})

			continue
		}

		m.Instances[u.InstanceID].CPUCredits = u.CPUCredits

		changed = append(changed, u.InstanceID)
	}

	m.saveLocked()

	return changed, failures
}

// ModifyInstanceMetadataOptions changes the instance metadata options of an
// instance; an option the update leaves empty keeps its value. The change
// applies at once.
func (m *MemoryStorage) ModifyInstanceMetadataOptions(_ context.Context, instanceID string, update InstanceMetadata) (*Instance, error) {
	if err := update.validate(); err != nil {
		return nil, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	inst, ok := m.Instances[instanceID]
	if !ok {
		return nil, instanceNotFound(instanceID)
	}

	if inst.State.Code == InstanceStateTerminated || inst.State.Code == InstanceStateShuttingDown {
		return nil, instanceStateError(instanceID, "modified")
	}

	current := inst.Metadata.resolved()

	if update.HTTPTokens != "" {
		current.HTTPTokens = update.HTTPTokens
	}

	if update.HTTPPutResponseHops != 0 {
		current.HTTPPutResponseHops = update.HTTPPutResponseHops
	}

	if update.HTTPEndpoint != "" {
		current.HTTPEndpoint = update.HTTPEndpoint
	}

	if update.HTTPProtocolIPv6 != "" {
		current.HTTPProtocolIPv6 = update.HTTPProtocolIPv6
	}

	if update.InstanceMetadataTags != "" {
		current.InstanceMetadataTags = update.InstanceMetadataTags
	}

	inst.Metadata = current

	m.saveLocked()

	return m.instanceViewLocked(inst), nil
}

// MonitorInstances handles the MonitorInstances action. DryRun is not
// supported.
func (s *Service) MonitorInstances(w http.ResponseWriter, r *http.Request) {
	changes, ok := s.monitorInstances(w, r, true)
	if !ok {
		return
	}

	writeEC2XMLResponse(w, XMLMonitorInstancesResponse{
		Xmlns: ec2XMLNS, RequestID: uuid.New().String(), InstancesSet: changes,
	})
}

// UnmonitorInstances handles the UnmonitorInstances action. DryRun is not
// supported.
func (s *Service) UnmonitorInstances(w http.ResponseWriter, r *http.Request) {
	changes, ok := s.monitorInstances(w, r, false)
	if !ok {
		return
	}

	writeEC2XMLResponse(w, XMLUnmonitorInstancesResponse{
		Xmlns: ec2XMLNS, RequestID: uuid.New().String(), InstancesSet: changes,
	})
}

// monitorInstances applies a MonitorInstances or UnmonitorInstances request,
// writing the error response and returning false when it fails.
func (s *Service) monitorInstances(w http.ResponseWriter, r *http.Request, enable bool) (XMLInstanceMonitorList, bool) {
	if !decodeEC2Form(w, r) {
		return XMLInstanceMonitorList{}, false
	}

	ids := parseIndexedListFromForm(r.Form, "InstanceId")
	if !requireEC2Parameter(w, len(ids) == 0, "InstanceId") {
		return XMLInstanceMonitorList{}, false
	}

	changes, err := s.storage.MonitorInstances(r.Context(), ids, enable)
	if err != nil {
		handleError(w, err)

		return XMLInstanceMonitorList{}, false
	}

	items := make([]XMLInstanceMonitoring, 0, len(changes))
	for _, c := range changes {
		items = append(items, XMLInstanceMonitoring{InstanceID: c.InstanceID, Monitoring: XMLMonitor{State: c.State}})
	}

	return XMLInstanceMonitorList{Items: items}, true
}

// DescribeInstanceCreditSpecifications handles the
// DescribeInstanceCreditSpecifications action. DryRun is not supported.
func (s *Service) DescribeInstanceCreditSpecifications(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	ids := parseIndexedListFromForm(r.Form, "InstanceId")

	page, err := parsePageRequest(r.Form, minCreditSpecificationsMaxResults, maxCreditSpecificationsMaxResults)
	if err != nil {
		handleError(w, err)

		return
	}

	if len(ids) > 0 && page.MaxResults > 0 {
		writeError(w, errCodeInvalidParameterCombination,
			"The parameter instanceId cannot be used with the parameter maxResults", http.StatusBadRequest)

		return
	}

	filters := parseFiltersFromForm(r.Form)
	if err := validateFilterNames(filters, "instance-id"); err != nil {
		handleError(w, err)

		return
	}

	specs, err := s.storage.DescribeInstanceCreditSpecifications(r.Context(), ids)
	if err != nil {
		handleError(w, err)

		return
	}

	specs = slices.DeleteFunc(specs, func(c InstanceCreditSpecification) bool {
		return !matchFilterValues(filters, func(string) []string { return []string{c.InstanceID} })
	})

	specs, next, err := paginate(specs, func(c InstanceCreditSpecification) string { return c.InstanceID }, page)
	if err != nil {
		handleError(w, err)

		return
	}

	items := make([]XMLInstanceCreditSpec, 0, len(specs))
	for _, c := range specs {
		items = append(items, XMLInstanceCreditSpec(c))
	}

	writeEC2XMLResponse(w, XMLDescribeInstanceCreditSpecificationsResponse{
		Xmlns:                          ec2XMLNS,
		RequestID:                      uuid.New().String(),
		InstanceCreditSpecificationSet: XMLInstanceCreditSpecSet{Items: items},
		NextToken:                      next,
	})
}

// ModifyInstanceCreditSpecification handles the ModifyInstanceCreditSpecification
// action. ClientToken and DryRun are not supported.
func (s *Service) ModifyInstanceCreditSpecification(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	groups := indexedGroups(r.Form, "InstanceCreditSpecification")
	if !requireEC2Parameter(w, len(groups) == 0, "InstanceCreditSpecification") {
		return
	}

	updates := make([]InstanceCreditSpecification, 0, len(groups))

	for _, g := range groups {
		spec := InstanceCreditSpecification{InstanceID: g["InstanceId"], CPUCredits: g["CpuCredits"]}

		if spec.InstanceID == "" || spec.CPUCredits == "" {
			writeError(w, errCodeMissingParameter,
				"The request must contain the parameters InstanceId and CpuCredits", http.StatusBadRequest)

			return
		}

		if spec.CPUCredits != cpuCreditsStandard && spec.CPUCredits != cpuCreditsUnlimited {
			handleError(w, invalidValue("CpuCredits", spec.CPUCredits))

			return
		}

		updates = append(updates, spec)
	}

	changed, failures := s.storage.ModifyInstanceCreditSpecification(r.Context(), updates)

	resp := XMLModifyInstanceCreditSpecificationResponse{Xmlns: ec2XMLNS, RequestID: uuid.New().String()}

	for _, id := range changed {
		resp.Successful.Items = append(resp.Successful.Items, XMLSuccessfulCredit{InstanceID: id})
	}

	for _, f := range failures {
		resp.Unsuccessful.Items = append(resp.Unsuccessful.Items, XMLUnsuccessfulCredit{
			InstanceID: f.InstanceID,
			Error:      XMLUnsuccessfulCredErr{Code: f.Code, Message: f.Message},
		})
	}

	writeEC2XMLResponse(w, resp)
}

// ModifyInstanceMetadataOptions handles the ModifyInstanceMetadataOptions
// action. DryRun is not supported.
func (s *Service) ModifyInstanceMetadataOptions(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	instanceID := r.Form.Get("InstanceId")
	if !requireEC2Parameter(w, instanceID == "", "InstanceId") {
		return
	}

	hops, err := formHopLimit(r.Form, "HttpPutResponseHopLimit")
	if err != nil {
		handleError(w, err)

		return
	}

	inst, err := s.storage.ModifyInstanceMetadataOptions(r.Context(), instanceID, InstanceMetadata{
		HTTPTokens:           r.Form.Get("HttpTokens"),
		HTTPPutResponseHops:  hops,
		HTTPEndpoint:         r.Form.Get("HttpEndpoint"),
		HTTPProtocolIPv6:     r.Form.Get("HttpProtocolIpv6"),
		InstanceMetadataTags: r.Form.Get("InstanceMetadataTags"),
	})
	if err != nil {
		handleError(w, err)

		return
	}

	// AWS answers with the options pending; the instance reads them applied.
	opts := convertToXMLInstance(inst).MetadataOptions
	opts.State = metadataStatePending

	writeEC2XMLResponse(w, XMLModifyInstanceMetadataOptionsResponse{
		Xmlns:           ec2XMLNS,
		RequestID:       uuid.New().String(),
		InstanceID:      inst.InstanceID,
		MetadataOptions: opts,
	})
}
