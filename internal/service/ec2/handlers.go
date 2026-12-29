// Package ec2 provides EC2 service emulation for kumo.
package ec2

import (
	"cmp"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

const ec2XMLNS = "http://ec2.amazonaws.com/doc/2016-11-15/"

// Error codes for EC2.
const (
	errInvalidParameter = "InvalidParameterValue"
	errInternalError    = "InternalError"
	errInvalidAction    = "InvalidAction"
)

// formBools reads the boolean parameters of a form, keeping the error of the
// first value that is not a boolean.
type formBools struct {
	form url.Values
	err  error
}

// get returns the value of the parameter, or nil without one.
func (f *formBools) get(key string) *bool {
	if !f.form.Has(key) {
		return nil
	}

	b, err := strconv.ParseBool(f.form.Get(key))
	if err != nil {
		f.err = cmp.Or(f.err, error(&Error{
			Code:    errInvalidParameter,
			Message: fmt.Sprintf("Value (%s) for parameter %s is invalid. Expecting 'true' or 'false'.", f.form.Get(key), key),
		}))

		return nil
	}

	return &b
}

// parseIndexedListFromForm returns values for keys of the form "<prefix>.N",
// ordered by N. Indexes start at 1 in AWS Query but we tolerate any positive
// integer. Missing indexes are skipped.
func parseIndexedListFromForm(form map[string][]string, prefix string) []string {
	type entry struct {
		idx int
		val string
	}

	entries := make([]entry, 0)

	for key, values := range form {
		suffix, ok := strings.CutPrefix(key, prefix+".")
		if !ok || len(values) == 0 {
			continue
		}

		// Reject nested keys like "Tag.1.Key" — only direct numeric suffix counts.
		if strings.Contains(suffix, ".") {
			continue
		}

		n, err := strconv.Atoi(suffix)
		if err != nil {
			continue
		}

		entries = append(entries, entry{idx: n, val: values[0]})
	}

	sort.Slice(entries, func(i, j int) bool { return entries[i].idx < entries[j].idx })

	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.val)
	}

	return out
}

// parseFiltersFromForm reads "Filter.N.Name" and "Filter.N.Value.M" entries
// into a Name -> []Value map.
func parseFiltersFromForm(form map[string][]string) map[string][]string {
	type filterAcc struct {
		name   string
		values []string
	}

	byIdx := make(map[int]*filterAcc)

	for key, values := range form {
		suffix, ok := strings.CutPrefix(key, "Filter.")
		if !ok || len(values) == 0 {
			continue
		}

		dot := strings.Index(suffix, ".")
		if dot < 0 {
			continue
		}

		n, err := strconv.Atoi(suffix[:dot])
		if err != nil {
			continue
		}

		field := suffix[dot+1:]

		entry, ok := byIdx[n]
		if !ok {
			entry = &filterAcc{}
			byIdx[n] = entry
		}

		switch {
		case field == "Name":
			entry.name = values[0]
		case strings.HasPrefix(field, "Value."):
			entry.values = append(entry.values, values[0])
		}
	}

	out := make(map[string][]string)

	for _, entry := range byIdx {
		if entry.name == "" {
			continue
		}

		out[entry.name] = append(out[entry.name], entry.values...)
	}

	return out
}

// DispatchAction routes the request to the appropriate handler based on Action
// parameter. A request with DryRun set reaches no handler.
func (s *Service) DispatchAction(w http.ResponseWriter, r *http.Request) {
	action := extractAction(r)
	handler := s.getActionHandler(action)

	if handler == nil {
		writeError(w, errInvalidAction, fmt.Sprintf("The action '%s' is not valid", action), http.StatusBadRequest)

		return
	}

	if refuseDryRun(w, r) {
		return
	}

	handler(w, r)
}

// getActionHandler returns the handler function for the given action.
func (s *Service) getActionHandler(action string) func(http.ResponseWriter, *http.Request) {
	handlers := map[string]func(http.ResponseWriter, *http.Request){
		// Instance operations
		"RunInstances":       s.RunInstances,
		"TerminateInstances": s.TerminateInstances,
		"DescribeInstances":  s.DescribeInstances,
		"StartInstances":     s.StartInstances,
		"StopInstances":      s.StopInstances,
		// Security group operations
		"CreateSecurityGroup":           s.CreateSecurityGroup,
		"DeleteSecurityGroup":           s.DeleteSecurityGroup,
		"AuthorizeSecurityGroupIngress": s.AuthorizeSecurityGroupIngress,
		"AuthorizeSecurityGroupEgress":  s.AuthorizeSecurityGroupEgress,
		"DescribeSecurityGroups":        s.DescribeSecurityGroups,
		"DescribeSecurityGroupRules":    s.DescribeSecurityGroupRules,
		"RevokeSecurityGroupIngress":    s.RevokeSecurityGroupIngress,
		"RevokeSecurityGroupEgress":     s.RevokeSecurityGroupEgress,
		// Key pair operations
		"CreateKeyPair":    s.CreateKeyPair,
		"DeleteKeyPair":    s.DeleteKeyPair,
		"DescribeKeyPairs": s.DescribeKeyPairs,
		// VPC operations
		"CreateVpc":    s.CreateVpc,
		"DeleteVpc":    s.DeleteVpc,
		"DescribeVpcs": s.DescribeVpcs,

		"AssociateVpcCidrBlock":    s.AssociateVpcCidrBlock,
		"DisassociateVpcCidrBlock": s.DisassociateVpcCidrBlock,
		// Subnet operations
		"CreateSubnet":    s.CreateSubnet,
		"DeleteSubnet":    s.DeleteSubnet,
		"DescribeSubnets": s.DescribeSubnets,
		// Internet gateway operations
		"CreateInternetGateway":    s.CreateInternetGateway,
		"AttachInternetGateway":    s.AttachInternetGateway,
		"DetachInternetGateway":    s.DetachInternetGateway,
		"DeleteInternetGateway":    s.DeleteInternetGateway,
		"DescribeInternetGateways": s.DescribeInternetGateways,
		// Route table operations
		"CreateRouteTable":    s.CreateRouteTable,
		"CreateRoute":         s.CreateRoute,
		"AssociateRouteTable": s.AssociateRouteTable,
		"DescribeRouteTables": s.DescribeRouteTables,
		// NAT gateway operations
		"CreateNatGateway":    s.CreateNatGateway,
		"DescribeNatGateways": s.DescribeNatGateways,
		// Tag operations
		"CreateTags":   s.CreateTags,
		"DeleteTags":   s.DeleteTags,
		"DescribeTags": s.DescribeTags,
		// VPC / Subnet attribute mutation
		"ModifyVpcAttribute":    s.ModifyVpcAttribute,
		"DescribeVpcAttribute":  s.DescribeVpcAttribute,
		"ModifySubnetAttribute": s.ModifySubnetAttribute,
		// Region / availability zone discovery
		"DescribeRegions":           s.DescribeRegions,
		"DescribeAvailabilityZones": s.DescribeAvailabilityZones,
		// AMI catalog
		"DescribeImages": s.DescribeImages,
	}

	return s.allHandlers(handlers)[action]
}

// readEC2JSONRequest reads and decodes JSON request body.
func readEC2JSONRequest(r *http.Request, v any) error {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return fmt.Errorf("failed to read request body: %w", err)
	}

	if len(body) == 0 {
		return nil
	}

	if err := json.Unmarshal(body, v); err != nil {
		return fmt.Errorf("failed to unmarshal JSON: %w", err)
	}

	return nil
}

// decodeEC2Request decodes the JSON request body into req, writing the
// standard EC2 decode-failure error and returning false on failure.
func decodeEC2Request(w http.ResponseWriter, r *http.Request, req any) bool {
	if err := readEC2JSONRequest(r, req); err != nil {
		writeError(w, errInvalidParameter, "Failed to parse request body", http.StatusBadRequest)

		return false
	}

	return true
}

// decodeEC2Form parses the request's form data, writing the standard EC2
// form-parse-failure error and returning false on failure.
func decodeEC2Form(w http.ResponseWriter, r *http.Request) bool {
	if err := r.ParseForm(); err != nil {
		writeError(w, errInvalidParameter, "Failed to parse form data", http.StatusBadRequest)

		return false
	}

	return true
}

// requireEC2Parameter writes the EC2 MissingParameter error for the parameter
// and returns false if missing is true.
func requireEC2Parameter(w http.ResponseWriter, missing bool, name string) bool {
	if missing {
		writeError(w, errCodeMissingParameter, "The request must contain the parameter "+name, http.StatusBadRequest)

		return false
	}

	return true
}

// extractAction extracts the action name from the request.
// It tries X-Amz-Target header first (set by QueryProtocolDispatcher),
// then falls back to URL query parameter.
func extractAction(r *http.Request) string {
	// Try X-Amz-Target header (format: "AmazonEC2.ActionName").
	target := r.Header.Get("X-Amz-Target")
	if target != "" {
		if idx := strings.LastIndex(target, "."); idx >= 0 {
			return target[idx+1:]
		}
	}

	// Fallback to URL query parameter.
	return r.URL.Query().Get("Action")
}

// writeEC2XMLResponse writes an XML response with HTTP 200 OK.
func writeEC2XMLResponse(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "text/xml; charset=utf-8")

	if id := reflect.Indirect(reflect.ValueOf(v)).FieldByName("RequestID"); id.IsValid() {
		setRequestIDHeaders(w, id.String())
	}

	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(xml.Header))
	_ = xml.NewEncoder(w).Encode(v)
}

// setRequestIDHeaders names the request in the two headers clients read it
// from, so they agree with the body.
func setRequestIDHeaders(w http.ResponseWriter, requestID string) {
	w.Header().Set("x-amz-request-id", requestID)
	w.Header().Set("x-amzn-RequestId", requestID)
}

// writeError writes an EC2 error response in XML format.
func writeError(w http.ResponseWriter, code, message string, status int) {
	requestID := uuid.New().String()

	w.Header().Set("Content-Type", "text/xml; charset=utf-8")
	setRequestIDHeaders(w, requestID)
	w.WriteHeader(status)
	_, _ = w.Write([]byte(xml.Header))
	_ = xml.NewEncoder(w).Encode(XMLErrorResponse{
		Errors: XMLErrors{
			Error: XMLError{
				Code:    code,
				Message: message,
			},
		},
		RequestID: requestID,
	})
}

// handleError handles EC2 errors and writes the appropriate response.
func handleError(w http.ResponseWriter, err error) {
	var ec2Err *Error
	if errors.As(err, &ec2Err) {
		writeError(w, ec2Err.Code, ec2Err.Message, http.StatusBadRequest)

		return
	}

	writeError(w, errInternalError, "Internal server error", http.StatusInternalServerError)
}
