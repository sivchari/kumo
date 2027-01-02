package elbv2

import (
	"encoding/xml"
	"net/http"

	"github.com/google/uuid"
)

// Limit is a quota of the account.
type Limit struct {
	Name string `xml:"Name"`
	Max  string `xml:"Max"`
}

// XMLLimits contains a list of quotas.
type XMLLimits struct {
	Members []Limit `xml:"member"`
}

// XMLDescribeAccountLimitsResponse is the XML response for
// DescribeAccountLimits.
type XMLDescribeAccountLimitsResponse struct {
	XMLName          xml.Name                       `xml:"DescribeAccountLimitsResponse"`
	Xmlns            string                         `xml:"xmlns,attr"`
	Result           XMLDescribeAccountLimitsResult `xml:"DescribeAccountLimitsResult"`
	ResponseMetadata XMLResponseMetadata            `xml:"ResponseMetadata"`
}

// XMLDescribeAccountLimitsResult contains the result of DescribeAccountLimits.
type XMLDescribeAccountLimitsResult struct {
	Limits     XMLLimits `xml:"Limits"`
	NextMarker string    `xml:"NextMarker,omitempty"`
}

// accountLimits returns the default quotas, under the names that the Limit type
// of the API reference lists.
func accountLimits() []Limit {
	return []Limit{
		// https://docs.aws.amazon.com/elasticloadbalancing/latest/application/load-balancer-limits.html
		{Name: "application-load-balancers", Max: "50"},
		{Name: "condition-values-per-alb-rule", Max: "5"},
		{Name: "condition-wildcards-per-alb-rule", Max: "6"},
		{Name: "listeners-per-application-load-balancer", Max: "50"},
		{Name: "rules-per-application-load-balancer", Max: "100"},
		{Name: "target-groups", Max: "3000"},
		{Name: "target-groups-per-action-on-application-load-balancer", Max: "5"},
		{Name: "target-groups-per-application-load-balancer", Max: "100"},
		{Name: "targets-per-application-load-balancer", Max: "1000"},
		// https://docs.aws.amazon.com/elasticloadbalancing/latest/network/load-balancer-limits.html
		{Name: "listeners-per-network-load-balancer", Max: "50"},
		{Name: "network-load-balancers", Max: "50"},
		{Name: "target-groups-per-action-on-network-load-balancer", Max: "5"},
		{Name: "targets-per-availability-zone-per-network-load-balancer", Max: "500"},
		{Name: "targets-per-network-load-balancer", Max: "3000"},
		// https://docs.aws.amazon.com/elasticloadbalancing/latest/gateway/quotas-limits.html
		{Name: "gateway-load-balancers", Max: "100"},
		{Name: "gateway-load-balancers-per-vpc", Max: "100"},
		{Name: "geneve-target-groups", Max: "100"},
		{Name: "targets-per-availability-zone-per-gateway-load-balancer", Max: "300"},
	}
}

// DescribeAccountLimits handles the DescribeAccountLimits action.
func (s *Service) DescribeAccountLimits(w http.ResponseWriter, r *http.Request) {
	page, next, err := pageOf(r.Form, accountLimits(), func(l Limit) string { return l.Name })
	if err != nil {
		handleELBError(w, err)

		return
	}

	writeELBXMLResponse(w, XMLDescribeAccountLimitsResponse{
		Xmlns: elbXMLNS,
		Result: XMLDescribeAccountLimitsResult{
			Limits:     XMLLimits{Members: page},
			NextMarker: next,
		},
		ResponseMetadata: XMLResponseMetadata{RequestID: uuid.New().String()},
	})
}
