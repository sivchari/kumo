package elbv2

import (
	"context"
	"encoding/xml"
	"net/http"
	"net/url"
	"slices"
	"strconv"

	"github.com/google/uuid"
)

const (
	errTooManyCertificates = "TooManyCertificates"

	// maxListenerCertificates is the default quota of certificates per load
	// balancer, which the default certificates do not count against.
	maxListenerCertificates = 25
)

// ListenerCertificate is a certificate as DescribeListenerCertificates reports
// it.
type ListenerCertificate struct {
	CertificateArn string `xml:"CertificateArn"`
	IsDefault      bool   `xml:"IsDefault"`
}

// XMLListenerCertificates contains a list of listener certificates.
type XMLListenerCertificates struct {
	Members []ListenerCertificate `xml:"member"`
}

// XMLAddListenerCertificatesResponse is the XML response for
// AddListenerCertificates.
type XMLAddListenerCertificatesResponse struct {
	XMLName          xml.Name                         `xml:"AddListenerCertificatesResponse"`
	Xmlns            string                           `xml:"xmlns,attr"`
	Result           XMLAddListenerCertificatesResult `xml:"AddListenerCertificatesResult"`
	ResponseMetadata XMLResponseMetadata              `xml:"ResponseMetadata"`
}

// XMLAddListenerCertificatesResult contains the result of
// AddListenerCertificates.
type XMLAddListenerCertificatesResult struct {
	Certificates XMLListenerCertificates `xml:"Certificates"`
}

// XMLRemoveListenerCertificatesResponse is the XML response for
// RemoveListenerCertificates.
type XMLRemoveListenerCertificatesResponse struct {
	XMLName          xml.Name            `xml:"RemoveListenerCertificatesResponse"`
	Xmlns            string              `xml:"xmlns,attr"`
	Result           struct{}            `xml:"RemoveListenerCertificatesResult"`
	ResponseMetadata XMLResponseMetadata `xml:"ResponseMetadata"`
}

// XMLDescribeListenerCertificatesResponse is the XML response for
// DescribeListenerCertificates.
type XMLDescribeListenerCertificatesResponse struct {
	XMLName          xml.Name                              `xml:"DescribeListenerCertificatesResponse"`
	Xmlns            string                                `xml:"xmlns,attr"`
	Result           XMLDescribeListenerCertificatesResult `xml:"DescribeListenerCertificatesResult"`
	ResponseMetadata XMLResponseMetadata                   `xml:"ResponseMetadata"`
}

// XMLDescribeListenerCertificatesResult contains the result of
// DescribeListenerCertificates.
type XMLDescribeListenerCertificatesResult struct {
	Certificates XMLListenerCertificates `xml:"Certificates"`
	NextMarker   string                  `xml:"NextMarker,omitempty"`
}

// secureListenerLocked returns the listener with the ARN, which has to use TLS.
// The caller must hold the lock.
func (m *MemoryStorage) secureListenerLocked(arn string) (*Listener, error) {
	listener, ok := m.Listeners[arn]
	if !ok {
		return nil, &Error{Code: errListenerNotFound, Message: "Listener '" + arn + "' not found"}
	}

	if !listener.isSecure() {
		return nil, &Error{Code: errValidation, Message: "Certificates belong to HTTPS and TLS listeners"}
	}

	return listener, nil
}

// certificateCountLocked returns how many certificates the listeners of the
// load balancer have besides their default ones. The caller must hold the lock.
func (m *MemoryStorage) certificateCountLocked(loadBalancerArn string) int {
	count := 0

	for _, listener := range m.Listeners {
		if listener.LoadBalancerArn == loadBalancerArn {
			count += len(listener.AdditionalCertificates)
		}
	}

	return count
}

// AddListenerCertificates adds certificates to the list of a listener; one that
// is in the list already is not added again.
func (m *MemoryStorage) AddListenerCertificates(_ context.Context, listenerArn string, certificates []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	listener, err := m.secureListenerLocked(listenerArn)
	if err != nil {
		return err
	}

	added := slices.Clone(listener.AdditionalCertificates)

	for _, certificate := range certificates {
		if !slices.Contains(added, certificate) {
			added = append(added, certificate)
		}
	}

	others := m.certificateCountLocked(listener.LoadBalancerArn) - len(listener.AdditionalCertificates)
	if others+len(added) > maxListenerCertificates {
		return &Error{Code: errTooManyCertificates, Message: "Too many certificates on the load balancer"}
	}

	listener.AdditionalCertificates = added

	m.saveLocked()

	return nil
}

// RemoveListenerCertificates removes certificates from the list of a listener.
// The default certificate cannot be removed unless the list holds it too.
func (m *MemoryStorage) RemoveListenerCertificates(_ context.Context, listenerArn string, certificates []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	listener, err := m.secureListenerLocked(listenerArn)
	if err != nil {
		return err
	}

	for _, certificate := range certificates {
		isDefault := slices.Contains(listener.Certificates, Certificate{CertificateArn: certificate})
		if isDefault && !slices.Contains(listener.AdditionalCertificates, certificate) {
			return &Error{Code: errOperationNotPermitted, Message: "The default certificate cannot be removed"}
		}
	}

	listener.AdditionalCertificates = slices.DeleteFunc(slices.Clone(listener.AdditionalCertificates),
		func(certificate string) bool { return slices.Contains(certificates, certificate) })

	m.saveLocked()

	return nil
}

// DescribeListenerCertificates returns the default certificate of a listener
// and those of its list.
func (m *MemoryStorage) DescribeListenerCertificates(_ context.Context, listenerArn string) ([]ListenerCertificate, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	listener, ok := m.Listeners[listenerArn]
	if !ok {
		return nil, &Error{Code: errListenerNotFound, Message: "Listener '" + listenerArn + "' not found"}
	}

	out := make([]ListenerCertificate, 0, len(listener.Certificates)+len(listener.AdditionalCertificates))
	for _, certificate := range listener.Certificates {
		out = append(out, ListenerCertificate{CertificateArn: certificate.CertificateArn, IsDefault: true})
	}

	for _, certificate := range listener.AdditionalCertificates {
		out = append(out, ListenerCertificate{CertificateArn: certificate})
	}

	return out, nil
}

// certificateArns returns the ARNs of the Certificates of a request, which has
// to name one.
func certificateArns(form url.Values) ([]string, error) {
	var arns []string

	for _, member := range memberList(form, "Certificates") {
		if arn := member.Get("CertificateArn"); arn != "" {
			arns = append(arns, arn)
		}
	}

	if len(arns) != 1 {
		return nil, &Error{Code: errValidation, Message: "Specify one certificate"}
	}

	return arns, nil
}

// AddListenerCertificates handles the AddListenerCertificates action.
func (s *Service) AddListenerCertificates(w http.ResponseWriter, r *http.Request) {
	arn, ok := requiredMember(w, r, "ListenerArn")
	if !ok {
		return
	}

	certificates, err := certificateArns(r.Form)
	if err == nil {
		err = s.storage.AddListenerCertificates(r.Context(), arn, certificates)
	}

	if err != nil {
		handleELBError(w, err)

		return
	}

	added := make([]ListenerCertificate, 0, len(certificates))
	for _, certificate := range certificates {
		added = append(added, ListenerCertificate{CertificateArn: certificate})
	}

	writeELBXMLResponse(w, XMLAddListenerCertificatesResponse{
		Xmlns:            elbXMLNS,
		Result:           XMLAddListenerCertificatesResult{Certificates: XMLListenerCertificates{Members: added}},
		ResponseMetadata: XMLResponseMetadata{RequestID: uuid.New().String()},
	})
}

// RemoveListenerCertificates handles the RemoveListenerCertificates action.
func (s *Service) RemoveListenerCertificates(w http.ResponseWriter, r *http.Request) {
	arn, ok := requiredMember(w, r, "ListenerArn")
	if !ok {
		return
	}

	certificates, err := certificateArns(r.Form)
	if err == nil {
		err = s.storage.RemoveListenerCertificates(r.Context(), arn, certificates)
	}

	if err != nil {
		handleELBError(w, err)

		return
	}

	writeELBXMLResponse(w, XMLRemoveListenerCertificatesResponse{
		Xmlns:            elbXMLNS,
		ResponseMetadata: XMLResponseMetadata{RequestID: uuid.New().String()},
	})
}

// DescribeListenerCertificates handles the DescribeListenerCertificates action.
func (s *Service) DescribeListenerCertificates(w http.ResponseWriter, r *http.Request) {
	arn, ok := requiredMember(w, r, "ListenerArn")
	if !ok {
		return
	}

	certificates, err := s.storage.DescribeListenerCertificates(r.Context(), arn)
	if err != nil {
		handleELBError(w, err)

		return
	}

	// The default certificate comes first, and stays apart from the same one in
	// the list.
	page, next, err := pageOf(r.Form, certificates, func(c ListenerCertificate) string {
		return strconv.FormatBool(!c.IsDefault) + " " + c.CertificateArn
	})
	if err != nil {
		handleELBError(w, err)

		return
	}

	writeELBXMLResponse(w, XMLDescribeListenerCertificatesResponse{
		Xmlns: elbXMLNS,
		Result: XMLDescribeListenerCertificatesResult{
			Certificates: XMLListenerCertificates{Members: page},
			NextMarker:   next,
		},
		ResponseMetadata: XMLResponseMetadata{RequestID: uuid.New().String()},
	})
}
