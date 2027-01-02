package elbv2

import (
	_ "embed"
	"encoding/xml"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/google/uuid"
)

const (
	errSSLPolicyNotFound = "SSLPolicyNotFound"

	sslPolicyPrefix = "ELBSecurityPolicy-"
)

// sslPolicyData is the policies as the documentation lists them; the file says
// where from.
//
//go:embed ssl_policies.txt
var sslPolicyData string

// SSLPolicy is a security policy of HTTPS and TLS listeners.
type SSLPolicy struct {
	Name                       string                    `xml:"Name"`
	SslProtocols               XMLSSLPolicyStrings       `xml:"SslProtocols"`
	Ciphers                    XMLSSLPolicyCipherMembers `xml:"Ciphers"`
	SupportedLoadBalancerTypes XMLSSLPolicyStrings       `xml:"SupportedLoadBalancerTypes"`
}

// XMLSSLPolicyStrings contains the protocols or load balancer types of a
// policy.
type XMLSSLPolicyStrings struct {
	Members []string `xml:"member"`
}

// SSLPolicyCipher is a cipher of a policy; the lower the priority, the more the
// cipher is preferred.
type SSLPolicyCipher struct {
	Name     string `xml:"Name"`
	Priority int    `xml:"Priority"`
}

// XMLSSLPolicyCipherMembers contains the ciphers of a policy.
type XMLSSLPolicyCipherMembers struct {
	Members []SSLPolicyCipher `xml:"member"`
}

// XMLSSLPolicies contains a list of security policies.
type XMLSSLPolicies struct {
	Members []SSLPolicy `xml:"member"`
}

// XMLDescribeSSLPoliciesResponse is the XML response for DescribeSSLPolicies.
type XMLDescribeSSLPoliciesResponse struct {
	XMLName          xml.Name                     `xml:"DescribeSSLPoliciesResponse"`
	Xmlns            string                       `xml:"xmlns,attr"`
	Result           XMLDescribeSSLPoliciesResult `xml:"DescribeSSLPoliciesResult"`
	ResponseMetadata XMLResponseMetadata          `xml:"ResponseMetadata"`
}

// XMLDescribeSSLPoliciesResult contains the result of DescribeSSLPolicies.
type XMLDescribeSSLPoliciesResult struct {
	SslPolicies XMLSSLPolicies `xml:"SslPolicies"`
	NextMarker  string         `xml:"NextMarker,omitempty"`
}

var sslPolicies = sync.OnceValue(func() []SSLPolicy { return parseSSLPolicies(sslPolicyData) })

// parseSSLPolicies reads the data file, which the tests keep well formed.
func parseSSLPolicies(data string) []SSLPolicy {
	var policies []SSLPolicy

	ciphers := map[string][]SSLPolicyCipher{}

	for line := range strings.Lines(data) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		if list, names, ok := strings.Cut(line, " = "); ok {
			for i, name := range strings.Fields(names) {
				ciphers[list] = append(ciphers[list], SSLPolicyCipher{Name: name, Priority: i + 1})
			}

			continue
		}

		fields := strings.Split(line, "|")
		types, protocols, list, names := fields[0], fields[1], fields[2], fields[3]

		for _, name := range strings.Fields(names) {
			policies = append(policies, SSLPolicy{
				Name:                       sslPolicyPrefix + name,
				SslProtocols:               XMLSSLPolicyStrings{Members: strings.Fields(protocols)},
				Ciphers:                    XMLSSLPolicyCipherMembers{Members: ciphers[list]},
				SupportedLoadBalancerTypes: XMLSSLPolicyStrings{Members: strings.Split(types, "+")},
			})
		}
	}

	return policies
}

// findSSLPolicies returns the named policies, or all of them without names,
// that a load balancer of the type supports.
func findSSLPolicies(names []string, loadBalancerType string) ([]SSLPolicy, error) {
	all := sslPolicies()

	for _, name := range names {
		if !slices.ContainsFunc(all, func(p SSLPolicy) bool { return p.Name == name }) {
			return nil, &Error{Code: errSSLPolicyNotFound, Message: "SSL policy '" + name + "' not found"}
		}
	}

	var found []SSLPolicy

	for i := range all {
		named := len(names) == 0 || slices.Contains(names, all[i].Name)
		supported := loadBalancerType == "" ||
			slices.Contains(all[i].SupportedLoadBalancerTypes.Members, loadBalancerType)

		if named && supported {
			found = append(found, all[i])
		}
	}

	return found, nil
}

// DescribeSSLPolicies handles the DescribeSSLPolicies action.
func (s *Service) DescribeSSLPolicies(w http.ResponseWriter, r *http.Request) {
	policies, err := findSSLPolicies(stringList(r.Form, "Names"), r.Form.Get("LoadBalancerType"))
	if err != nil {
		handleELBError(w, err)

		return
	}

	page, next, err := pageOf(r.Form, policies, func(p SSLPolicy) string { return p.Name })
	if err != nil {
		handleELBError(w, err)

		return
	}

	writeELBXMLResponse(w, XMLDescribeSSLPoliciesResponse{
		Xmlns: elbXMLNS,
		Result: XMLDescribeSSLPoliciesResult{
			SslPolicies: XMLSSLPolicies{Members: page},
			NextMarker:  next,
		},
		ResponseMetadata: XMLResponseMetadata{RequestID: uuid.New().String()},
	})
}
