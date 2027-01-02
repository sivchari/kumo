package elbv2

import (
	"context"
	"maps"
	"net/http"

	"github.com/google/uuid"
)

// mtlsHeaders and responseHeaders name the attributes of an Application Load
// Balancer listener that hold a header, all empty by default.
var (
	mtlsHeaders = []string{
		"x_amzn_mtls_clientcert_serial_number", "x_amzn_mtls_clientcert_issuer", "x_amzn_mtls_clientcert_subject",
		"x_amzn_mtls_clientcert_validity", "x_amzn_mtls_clientcert_leaf", "x_amzn_mtls_clientcert",
		"x_amzn_tls_version", "x_amzn_tls_cipher_suite",
	}
	responseHeaders = []string{
		"strict_transport_security", "access_control_allow_origin", "access_control_allow_methods",
		"access_control_allow_headers", "access_control_allow_credentials", "access_control_expose_headers",
		"access_control_max_age", "content_security_policy", "x_content_type_options", "x_frame_options",
	}
)

// defaultListenerAttributes returns the attributes that AWS gives a listener of
// the protocol on a load balancer of the type.
func defaultListenerAttributes(lbType, protocol string) map[string]string {
	out := map[string]string{}

	switch {
	case lbType == "application":
		out["routing.http.response.server.enabled"] = attrValueTrue

		for _, header := range responseHeaders {
			out["routing.http.response."+header+".header_value"] = ""
		}

		if protocol == protocolHTTPS {
			for _, header := range mtlsHeaders {
				out["routing.http.request."+header+".header_name"] = ""
			}
		}
	case lbType == "gateway":
		out["tcp.idle_timeout.seconds"] = "350"
		out["send_tcp_reset.on_idle_timeout.enabled"] = attrValueFalse
	case protocol == protocolTCP:
		out["tcp.idle_timeout.seconds"] = "350"
	}

	return out
}

// DescribeListenerAttributes returns the attributes of a listener.
func (m *MemoryStorage) DescribeListenerAttributes(_ context.Context, listenerArn string) (map[string]string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	listener, ok := m.Listeners[listenerArn]
	if !ok {
		return nil, &Error{Code: errListenerNotFound, Message: "Listener '" + listenerArn + "' not found"}
	}

	return m.listenerAttributesLocked(listener), nil
}

// ModifyListenerAttributes sets attributes of a listener and returns all of
// them.
func (m *MemoryStorage) ModifyListenerAttributes(_ context.Context, listenerArn string, attrs map[string]string) (map[string]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	listener, ok := m.Listeners[listenerArn]
	if !ok {
		return nil, &Error{Code: errListenerNotFound, Message: "Listener '" + listenerArn + "' not found"}
	}

	if listener.Attributes == nil {
		listener.Attributes = map[string]string{}
	}

	maps.Copy(listener.Attributes, attrs)
	m.saveLocked()

	return m.listenerAttributesLocked(listener), nil
}

func (m *MemoryStorage) listenerAttributesLocked(listener *Listener) map[string]string {
	var lbType string
	if lb, ok := m.LoadBalancers[listener.LoadBalancerArn]; ok {
		lbType = lb.Type
	}

	out := defaultListenerAttributes(lbType, listener.Protocol)
	maps.Copy(out, listener.Attributes)

	return out
}

// DescribeListenerAttributes handles the DescribeListenerAttributes action.
func (s *Service) DescribeListenerAttributes(w http.ResponseWriter, r *http.Request) {
	arn, ok := requiredMember(w, r, "ListenerArn")
	if !ok {
		return
	}

	attrs, err := s.storage.DescribeListenerAttributes(r.Context(), arn)
	if err != nil {
		handleELBError(w, err)

		return
	}

	writeELBXMLResponse(w, XMLDescribeListenerAttributesResponse{
		Xmlns:            elbXMLNS,
		Result:           XMLListenerAttributesResult{Attributes: attributesToXML(attrs)},
		ResponseMetadata: XMLResponseMetadata{RequestID: uuid.New().String()},
	})
}

// ModifyListenerAttributes handles the ModifyListenerAttributes action.
func (s *Service) ModifyListenerAttributes(w http.ResponseWriter, r *http.Request) {
	arn, ok := requiredMember(w, r, "ListenerArn")
	if !ok {
		return
	}

	attrs, err := s.storage.ModifyListenerAttributes(r.Context(), arn, attributeMap(r.Form))
	if err != nil {
		handleELBError(w, err)

		return
	}

	writeELBXMLResponse(w, XMLModifyListenerAttributesResponse{
		Xmlns:            elbXMLNS,
		Result:           XMLListenerAttributesResult{Attributes: attributesToXML(attrs)},
		ResponseMetadata: XMLResponseMetadata{RequestID: uuid.New().String()},
	})
}
