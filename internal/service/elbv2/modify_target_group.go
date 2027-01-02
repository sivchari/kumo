package elbv2

import (
	"cmp"
	"context"
	"encoding/xml"
	"errors"
	"net/http"
	"net/url"

	"github.com/google/uuid"
)

// ModifyTargetGroupRequest represents a ModifyTargetGroup request. Settings
// that are zero or nil are left as they are.
type ModifyTargetGroupRequest struct {
	TargetGroupArn             string
	HealthCheckProtocol        string
	HealthCheckPort            string
	HealthCheckPath            string
	HealthCheckEnabled         *bool
	HealthCheckIntervalSeconds int
	HealthCheckTimeoutSeconds  int
	HealthyThresholdCount      int
	UnhealthyThresholdCount    int
	Matcher                    *Matcher
}

// XMLModifyTargetGroupResponse is the XML response for ModifyTargetGroup.
type XMLModifyTargetGroupResponse struct {
	XMLName          xml.Name                   `xml:"ModifyTargetGroupResponse"`
	Xmlns            string                     `xml:"xmlns,attr"`
	Result           XMLCreateTargetGroupResult `xml:"ModifyTargetGroupResult"`
	ResponseMetadata XMLResponseMetadata        `xml:"ResponseMetadata"`
}

func modifyTargetGroupRequest(form url.Values) (*ModifyTargetGroupRequest, error) {
	enabled, enabledErr := boolMember(form, "HealthCheckEnabled")
	interval, intervalErr := intMember(form, "HealthCheckIntervalSeconds")
	timeout, timeoutErr := intMember(form, "HealthCheckTimeoutSeconds")
	healthy, healthyErr := intMember(form, "HealthyThresholdCount")
	unhealthy, unhealthyErr := intMember(form, "UnhealthyThresholdCount")

	if err := errors.Join(enabledErr, intervalErr, timeoutErr, healthyErr, unhealthyErr); err != nil {
		return nil, err
	}

	req := &ModifyTargetGroupRequest{
		TargetGroupArn:             form.Get("TargetGroupArn"),
		HealthCheckProtocol:        form.Get("HealthCheckProtocol"),
		HealthCheckPort:            form.Get("HealthCheckPort"),
		HealthCheckPath:            form.Get("HealthCheckPath"),
		HealthCheckIntervalSeconds: interval,
		HealthCheckTimeoutSeconds:  timeout,
		HealthyThresholdCount:      healthy,
		UnhealthyThresholdCount:    unhealthy,
	}

	if form.Has("HealthCheckEnabled") {
		req.HealthCheckEnabled = &enabled
	}

	if matcher := structMembers(form, "Matcher"); matcher != nil {
		req.Matcher = &Matcher{HTTPCode: matcher.Get("HttpCode"), GrpcCode: matcher.Get("GrpcCode")}
	}

	return req, nil
}

// ModifyTargetGroup changes the health check of a target group.
func (m *MemoryStorage) ModifyTargetGroup(_ context.Context, req *ModifyTargetGroupRequest) (*TargetGroup, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	tg, ok := m.TargetGroups[req.TargetGroupArn]
	if !ok {
		return nil, &Error{Code: errTargetGroupNotFound, Message: "Target group '" + req.TargetGroupArn + "' not found"}
	}

	tg.HealthCheckProtocol = cmp.Or(req.HealthCheckProtocol, tg.HealthCheckProtocol)
	tg.HealthCheckPort = cmp.Or(req.HealthCheckPort, tg.HealthCheckPort)
	tg.HealthCheckPath = cmp.Or(req.HealthCheckPath, tg.HealthCheckPath)
	tg.HealthCheckIntervalSeconds = cmp.Or(req.HealthCheckIntervalSeconds, tg.HealthCheckIntervalSeconds)
	tg.HealthCheckTimeoutSeconds = cmp.Or(req.HealthCheckTimeoutSeconds, tg.HealthCheckTimeoutSeconds)
	tg.HealthyThresholdCount = cmp.Or(req.HealthyThresholdCount, tg.HealthyThresholdCount)
	tg.UnhealthyThresholdCount = cmp.Or(req.UnhealthyThresholdCount, tg.UnhealthyThresholdCount)

	// Only lambda groups can have their health check turned off.
	if tg.TargetType == targetTypeLambda && req.HealthCheckEnabled != nil {
		tg.HealthCheckEnabled = *req.HealthCheckEnabled
	}

	tg.applyHealthCheckChange(req.Matcher)
	m.saveLocked()

	return tg.clone(), nil
}

// applyHealthCheckChange gives the group the path and success codes that its
// health check protocol has, keeping those it had unless matcher replaces them.
func (tg *TargetGroup) applyHealthCheckChange(matcher *Matcher) {
	wanted := Matcher{HTTPCode: tg.Matcher, GrpcCode: tg.GrpcCode}
	tg.Matcher, tg.GrpcCode = "", ""

	if !isHTTP(tg.HealthCheckProtocol) {
		wanted, tg.HealthCheckPath = Matcher{}, ""
	} else {
		tg.HealthCheckPath = cmp.Or(tg.HealthCheckPath, "/")
	}

	if matcher != nil {
		wanted = *matcher
	}

	tg.applyMatcher(&wanted)
}

// ModifyTargetGroup handles the ModifyTargetGroup action.
func (s *Service) ModifyTargetGroup(w http.ResponseWriter, r *http.Request) {
	if _, ok := requiredMember(w, r, "TargetGroupArn"); !ok {
		return
	}

	req, err := modifyTargetGroupRequest(r.Form)
	if err != nil {
		handleELBError(w, err)

		return
	}

	tg, err := s.storage.ModifyTargetGroup(r.Context(), req)
	if err != nil {
		handleELBError(w, err)

		return
	}

	writeELBXMLResponse(w, XMLModifyTargetGroupResponse{
		Xmlns: elbXMLNS,
		Result: XMLCreateTargetGroupResult{
			TargetGroups: XMLTargetGroups{Members: []XMLTargetGroup{convertToXMLTargetGroup(tg)}},
		},
		ResponseMetadata: XMLResponseMetadata{RequestID: uuid.New().String()},
	})
}
