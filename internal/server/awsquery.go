package server

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
)

// Identifiers of the services whose Query requests can be mistaken for one
// another.
const (
	queryAutoScaling      = "autoscaling"
	queryCloudFormation   = "cloudformation"
	queryCloudWatch       = "cloudwatch"
	queryDocumentDB       = "docdb"
	queryEC2              = "ec2"
	queryElasticBeanstalk = "elasticbeanstalk"
	queryELBv2            = "elasticloadbalancingv2"
	queryIAM              = "iam"
	queryNeptune          = "neptune"
	queryRDS              = "rds"
)

// QueryServiceHandler handles Query protocol requests for a specific service.
type QueryServiceHandler func(w http.ResponseWriter, r *http.Request)

// queryHandlerEntry holds a handler and its associated metadata.
type queryHandlerEntry struct {
	handler       QueryServiceHandler
	servicePrefix string
}

// QueryProtocolDispatcher routes AWS Query protocol requests to the appropriate service
// based on the Action parameter and User-Agent header.
// The User-Agent header must contain an api/{service} token (set by AWS SDK v2)
// to identify the target service.
type QueryProtocolDispatcher struct {
	// handlers maps service prefix to service handler.
	handlers map[string]QueryServiceHandler
	// actionHandlers maps serviceIdentifier -> action -> handler entry.
	actionHandlers map[string]map[string]queryHandlerEntry
	// owners maps serviceIdentifier to what tells the resources of the service
	// from those of others signing with the same name.
	owners map[string]service.QueryResourceOwner
}

// NewQueryProtocolDispatcher creates a new Query protocol dispatcher.
func NewQueryProtocolDispatcher() *QueryProtocolDispatcher {
	return &QueryProtocolDispatcher{
		handlers:       make(map[string]QueryServiceHandler),
		actionHandlers: make(map[string]map[string]queryHandlerEntry),
		owners:         make(map[string]service.QueryResourceOwner),
	}
}

// RegisterResourceOwner registers what tells which requests concern the service
// of serviceIdentifier.
func (d *QueryProtocolDispatcher) RegisterResourceOwner(serviceIdentifier string, owner service.QueryResourceOwner) {
	d.owners[serviceIdentifier] = owner
}

// Register registers a service handler.
func (d *QueryProtocolDispatcher) Register(serviceName string, handler QueryServiceHandler) {
	d.handlers[serviceName] = handler
}

// RegisterAction registers a handler for a specific action under a service identifier.
func (d *QueryProtocolDispatcher) RegisterAction(action, servicePrefix, serviceIdentifier string, handler QueryServiceHandler) {
	if d.actionHandlers[serviceIdentifier] == nil {
		d.actionHandlers[serviceIdentifier] = make(map[string]queryHandlerEntry)
	}

	d.actionHandlers[serviceIdentifier][action] = queryHandlerEntry{
		handler:       handler,
		servicePrefix: servicePrefix,
	}
}

// ServeHTTP implements http.Handler and dispatches to the appropriate service.
func (d *QueryProtocolDispatcher) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	svcID := parseServiceFromUserAgent(r.Header.Get("User-Agent"))

	// The form is in the body, so it can only be parsed once that is plain.
	if refused := decompressRequest(r); refused != nil {
		writeQueryErrorStatus(w, isEC2Request(svcID, ""), refused.status, refused.queryCode, refused.message)

		return
	}

	if err := r.ParseForm(); err != nil {
		writeQueryError(w, isEC2Request(svcID, ""), "InvalidParameterValue", "Failed to parse form data")

		return
	}

	ec2 := isEC2Request(svcID, r.FormValue("Version"))

	action := r.FormValue("Action")
	if action == "" {
		writeQueryError(w, ec2, "MissingAction", "Action parameter is required")

		return
	}

	entry, err := d.resolveHandler(svcID, action)
	if err != nil && svcID == "" {
		entry, err = d.resolveUnnamed(r, action, err)
	}

	if holder, ok := d.resolveNamedResource(r, svcID, action); ok {
		entry, err = holder, nil
	}

	if svcID == queryRDS && rdsSharedDescribes[action] {
		entry, err = d.resolveRDSDescribe(r, action, entry)
	}

	if err != nil {
		writeQueryError(w, ec2, err.code, err.message)

		return
	}

	// Convert form data to JSON and dispatch.
	jsonBody := formToJSON(r.Form)
	r.Body = io.NopCloser(bytes.NewReader(jsonBody))
	r.ContentLength = int64(len(jsonBody))
	r.Header.Set("Content-Type", "application/x-amz-json-1.0")
	r.Header.Set("X-Amz-Target", entry.servicePrefix+"."+action)
	entry.handler(w, service.WithQueryProtocol(r))
}

// queryResolveError represents an error during handler resolution.
type queryResolveError struct {
	code    string
	message string
}

// resolveHandler finds the handler for the given service ID and action.
func (d *QueryProtocolDispatcher) resolveHandler(svcID, action string) (queryHandlerEntry, *queryResolveError) {
	if svcID != "" {
		return d.resolveByService(svcID, action)
	}

	return d.resolveByFallback(action)
}

func (d *QueryProtocolDispatcher) resolveByService(svcID, action string) (queryHandlerEntry, *queryResolveError) {
	actions, ok := d.actionHandlers[svcID]
	if !ok {
		return queryHandlerEntry{}, &queryResolveError{"UnknownService", "Unknown service: " + svcID}
	}

	entry, ok := actions[action]
	if !ok && slices.Contains(rdsGroupActions[action], svcID) {
		entry, ok = d.actionHandlers[queryRDS][action]
	}

	if !ok {
		return queryHandlerEntry{}, &queryResolveError{"UnknownAction", "Action " + action + " is not supported for service " + svcID}
	}

	return entry, nil
}

// unnamedOwners names the service that answers an action for a request that
// says nothing about which service it means, being the one that had the action
// to itself before another implemented it too.
var unnamedOwners = map[string]string{
	"AddTagsToResource":          queryRDS,
	"DeleteDBClusterSnapshot":    queryRDS,
	"DeletePolicy":               queryIAM,
	"DeleteTags":                 queryEC2,
	"DescribeDBClusterSnapshots": queryRDS,
	"GetTemplate":                queryCloudFormation,
	"ModifyDBInstance":           queryRDS,
	"RemoveTagsFromResource":     queryRDS,
}

// signingIdentifiers maps each signing name that is not simply the identifier of
// one service to the identifiers of the services signing with it. Classic Load
// Balancing signs the same way as v2, but kumo implements only v2.
var signingIdentifiers = map[string][]string{
	"elasticloadbalancing": {queryELBv2},
	"monitoring":           {queryCloudWatch},
	queryRDS:               {queryDocumentDB, queryNeptune, queryRDS},
}

// resolveUnnamed returns the handler for a request without an api/ name in its
// User-Agent, as the AWS CLI sends: the service it is signed for, else the one
// of those sharing the signing name that it concerns, or else the established
// owner of the action. It returns unresolved when none of these settles it.
func (d *QueryProtocolDispatcher) resolveUnnamed(r *http.Request, action string, unresolved *queryResolveError) (queryHandlerEntry, *queryResolveError) {
	if entry, ok := d.resolveBySigningName(sigV4SigningName(r), action); ok {
		return entry, nil
	}

	entry, err := d.resolveShared(r, action, unresolved)
	if err != unresolved {
		return entry, err
	}

	if entry, ok := d.actionHandlers[unnamedOwners[action]][action]; ok {
		return entry, nil
	}

	return queryHandlerEntry{}, unresolved
}

// resolveBySigningName returns the handler of action when exactly one of the
// services signing with signingName has it. When several do, the name does not
// say which is meant, and answering from the wrong one is worse than refusing.
func (d *QueryProtocolDispatcher) resolveBySigningName(signingName, action string) (queryHandlerEntry, bool) {
	identifiers, listed := signingIdentifiers[signingName]
	if !listed {
		identifiers = []string{signingName}
	}

	var entry queryHandlerEntry

	owners := 0

	for _, identifier := range identifiers {
		if e, ok := d.actionHandlers[identifier][action]; ok {
			entry = e
			owners++
		}
	}

	return entry, owners == 1
}

// ambiguousActionError is the error for an action that several services could
// answer.
func ambiguousActionError(action string) *queryResolveError {
	return &queryResolveError{"AmbiguousAction", "Action " + action + " matches multiple services; send a User-Agent with api/ identifier"}
}

func (d *QueryProtocolDispatcher) resolveByFallback(action string) (queryHandlerEntry, *queryResolveError) {
	var entry queryHandlerEntry

	var found bool

	for _, actions := range d.actionHandlers {
		if e, ok := actions[action]; ok {
			if found {
				return queryHandlerEntry{}, ambiguousActionError(action)
			}

			entry = e
			found = true
		}
	}

	if !found {
		return queryHandlerEntry{}, &queryResolveError{"UnknownAction", "Action " + action + " is not supported"}
	}

	return entry, nil
}

// userAgentSpellings maps the api/ names of the SDKs that derive them from a
// service ID of several words to the identifier the service registers. The
// JavaScript and Kotlin SDKs replace each space with a hyphen, the Java and
// Ruby SDKs with an underscore. The Go and Rust SDKs drop the spaces, which
// gives the identifier itself.
var userAgentSpellings = map[string]string{
	"auto-scaling":              queryAutoScaling,
	"auto_scaling":              queryAutoScaling,
	"elastic-beanstalk":         queryElasticBeanstalk,
	"elastic_beanstalk":         queryElasticBeanstalk,
	"elastic-load-balancing-v2": queryELBv2,
	"elastic_load_balancing_v2": queryELBv2,
}

// spacedServiceIDs rewrites the api/ names of the .NET and C++ SDKs, which keep
// the spaces of a service ID, so that each stays one User-Agent token.
var spacedServiceIDs = strings.NewReplacer(
	"api/Auto Scaling", "api/Auto_Scaling",
	"api/Elastic Beanstalk", "api/Elastic_Beanstalk",
	"api/Elastic Load Balancing v2", "api/Elastic_Load_Balancing_v2",
)

// parseServiceFromUserAgent extracts the service identifier from the AWS SDK User-Agent header.
// The User-Agent contains a token like "api/rds#1.5.0"; this function returns "rds".
// Returns empty string if no api/ token is found.
//
// terraform-provider-aws (and a few other SDK consumers) sometimes use "/"
// instead of "#" as the version separator (e.g. "api/monitoring/1.0"), so
// both are accepted.
func parseServiceFromUserAgent(userAgent string) string {
	for _, token := range strings.Split(spacedServiceIDs.Replace(userAgent), " ") {
		after, found := strings.CutPrefix(token, "api/")
		if !found {
			continue
		}

		// Strip version suffix: "rds#1.5.0" / "rds/1.5.0" -> "rds"
		name, _, _ := strings.Cut(after, "#")
		name, _, _ = strings.Cut(name, "/")
		name = strings.ToLower(name)

		if identifier, ok := userAgentSpellings[name]; ok {
			return identifier
		}

		return name
	}

	return ""
}

// indexedEntry holds a value with its original index from the query parameter.
type indexedEntry struct {
	index int
	value string
}

// formToJSON converts form values to JSON.
func formToJSON(form map[string][]string) []byte {
	result := make(map[string]any)
	indexedArrays := make(map[string][]indexedEntry)

	for key, values := range form {
		if key == "Action" || key == "Version" {
			continue
		}

		// Check for indexed array pattern: Name.1, Name.2, etc.
		if idx := strings.LastIndex(key, "."); idx > 0 {
			suffix := key[idx+1:]

			n, err := strconv.Atoi(suffix)
			if err == nil {
				baseName := key[:idx]
				if len(values) == 1 {
					indexedArrays[baseName] = append(indexedArrays[baseName], indexedEntry{index: n, value: values[0]})
				}

				continue
			}
		}

		assignFormValue(result, key, values)
	}

	// Add indexed arrays to result, sorted by original index.
	// Handle two patterns:
	// 1. List.member.N pattern (AWS Query Protocol lists) -> strip ".member" to get "List"
	// 2. Simple InstanceId.N pattern -> pluralize to "InstanceIds"
	for baseName, entries := range indexedArrays {
		sort.Slice(entries, func(i, j int) bool {
			return entries[i].index < entries[j].index
		})

		arr := make([]string, 0, len(entries))
		for _, e := range entries {
			arr = append(arr, e.value)
		}

		var keyName string

		if stripped, found := strings.CutSuffix(baseName, ".member"); found {
			// AWS Query Protocol list pattern: Subnets.member.1 -> Subnets
			keyName = stripped
		} else {
			// Simple indexed pattern: InstanceId.1 -> InstanceIds
			keyName = baseName + "s"
		}

		result[keyName] = arr
	}

	// Handle struct-list patterns like Tags.member.N.Key/Value.
	result = flattenMemberStructs(result)

	// Handle nested attributes (like Attributes.entry.N.key/value).
	result = flattenAttributes(result)

	// Handle MessageAttributes.entry.N.Name / Value.DataType / Value.StringValue / Value.BinaryValue.
	result = flattenMessageAttributes(result)

	jsonBytes, _ := json.Marshal(result)

	return jsonBytes
}

// messageAttributesPrefix is the Query-protocol prefix of SNS/SQS message
// attribute entries, whose values are kept verbatim.
const messageAttributesPrefix = "MessageAttributes.entry."

// messageAttributesInfix is the same prefix when the attributes belong to a
// list member, as in "PublishBatchRequestEntries.member.1.MessageAttributes.entry.1.Name".
const messageAttributesInfix = "." + messageAttributesPrefix

// assignFormValue stores a non-indexed form field. Message attribute values
// are opaque strings ("42" or "true" must stay strings); every other single
// value goes through parseFormValue and repeated values become a list.
func assignFormValue(result map[string]any, key string, values []string) {
	switch {
	case len(values) == 1 && isMessageAttributeKey(key):
		result[key] = values[0]
	case len(values) == 1:
		result[key] = parseFormValue(values[0])
	case len(values) > 1:
		result[key] = values
	}
}

// isMessageAttributeKey reports whether key addresses a message attribute,
// either at the top level or inside a list member.
func isMessageAttributeKey(key string) bool {
	return strings.HasPrefix(key, messageAttributesPrefix) || strings.Contains(key, messageAttributesInfix)
}

// parseFormValue converts a form value string to appropriate JSON type.
// Numeric strings are converted to numbers for proper JSON unmarshaling.
func parseFormValue(s string) any {
	if i, err := strconv.ParseInt(s, 10, 64); err == nil && strconv.FormatInt(i, 10) == s {
		return i
	}

	switch s {
	case "true":
		return true
	case "false":
		return false
	}

	return s
}

// flattenMemberStructs converts "<Base>.member.<N>.<Field>" form keys into an
// array of objects, e.g. Tags.member.1.Key / Tags.member.1.Value becomes
// {"Tags": [{"Key": "...", "Value": "..."}]}.
//
// Plain scalar member lists (e.g. Subnets.member.1) are already consumed by
// the numeric indexed-array pass in formToJSON and never reach this
// function. Entry-based patterns (Attributes.entry.N, MessageAttributes.entry.N)
// use ".entry." rather than ".member." and are handled by their own flatten
// functions, so there is no overlap.
func flattenMemberStructs(data map[string]any) map[string]any {
	result := make(map[string]any)
	groups := make(map[string]map[int]map[string]any) // base -> index -> field -> value

	for key, value := range data {
		base, idx, field, ok := parseMemberStructKey(key)
		if !ok {
			result[key] = value

			continue
		}

		if groups[base] == nil {
			groups[base] = make(map[int]map[string]any)
		}

		if groups[base][idx] == nil {
			groups[base][idx] = make(map[string]any)
		}

		groups[base][idx][field] = value
	}

	for base, byIndex := range groups {
		result[base] = membersInOrder(byIndex)
	}

	return result
}

// membersInOrder returns the members sorted by index, each with its message
// attributes folded by flattenMessageAttributes and its dotted field paths
// expanded by nestFields.
func membersInOrder(byIndex map[int]map[string]any) []map[string]any {
	indices := slices.Sorted(maps.Keys(byIndex))

	arr := make([]map[string]any, 0, len(indices))
	for _, i := range indices {
		arr = append(arr, nestFields(flattenMessageAttributes(byIndex[i])))
	}

	return arr
}

// nestFields expands the dotted field paths of a member into nested objects,
// and "<Name>.member.<N>.<Field>" paths into lists of objects, e.g.
// MetricStat.Metric.Dimensions.member.1.Name becomes
// {"MetricStat": {"Metric": {"Dimensions": [{"Name": ...}]}}}.
func nestFields(fields map[string]any) map[string]any {
	result := make(map[string]any, len(fields))
	children := make(map[string]map[string]any)

	for key, value := range fields {
		head, rest, found := strings.Cut(key, ".")
		if !found {
			result[key] = value

			continue
		}

		if children[head] == nil {
			children[head] = make(map[string]any)
		}

		children[head][rest] = value
	}

	for head, child := range children {
		if members, ok := groupMembers(child); ok {
			result[head] = membersInOrder(members)
		} else {
			result[head] = nestFields(child)
		}
	}

	return result
}

// groupMembers groups "member.<N>.<Field>" keys by index. ok is false unless
// every key has that shape.
func groupMembers(fields map[string]any) (map[int]map[string]any, bool) {
	byIndex := make(map[int]map[string]any)

	for key, value := range fields {
		rest, found := strings.CutPrefix(key, "member.")
		if !found {
			return nil, false
		}

		idxStr, field, found := strings.Cut(rest, ".")

		n, err := strconv.Atoi(idxStr)
		if !found || err != nil {
			return nil, false
		}

		if byIndex[n] == nil {
			byIndex[n] = make(map[string]any)
		}

		byIndex[n][field] = value
	}

	return byIndex, true
}

// parseMemberStructKey parses a "<Base>.member.<N>.<Field>" key. Field may be
// a dotted path into nested structures, which nestFields expands. ok is false
// for any other shape of key.
func parseMemberStructKey(key string) (base string, index int, field string, ok bool) {
	const marker = ".member."

	memberIdx := strings.Index(key, marker)
	if memberIdx < 0 {
		return "", 0, "", false
	}

	base = key[:memberIdx]
	rest := key[memberIdx+len(marker):] // "<N>.<Field>"

	dotIdx := strings.Index(rest, ".")
	if dotIdx < 0 {
		return "", 0, "", false
	}

	idxStr := rest[:dotIdx]
	field = rest[dotIdx+1:]

	n, err := strconv.Atoi(idxStr)
	if err != nil {
		return "", 0, "", false
	}

	return base, n, field, true
}

// flattenAttributes converts nested Query protocol attributes to JSON format.
func flattenAttributes(data map[string]any) map[string]any {
	result := make(map[string]any)
	attrs := make(map[string]string)

	for key, value := range data {
		if !strings.HasPrefix(key, "Attributes.entry.") {
			result[key] = value

			continue
		}

		parseAttributeEntry(key, value, attrs)
	}

	buildAttributesMap(attrs, result)

	return result
}

// parseAttributeEntry parses an Attributes.entry.N.key/value pattern.
func parseAttributeEntry(key string, value any, attrs map[string]string) {
	parts := strings.Split(key, ".")
	if len(parts) != 4 {
		return
	}

	idx := parts[2]
	field := parts[3]

	strValue, ok := value.(string)
	if !ok {
		strValue = fmt.Sprint(value)
	}

	switch field {
	case "key":
		attrs[idx+"_key"] = strValue
	case "value":
		attrs[idx+"_value"] = strValue
	}
}

// buildAttributesMap builds the Attributes map from parsed key/value pairs.
func buildAttributesMap(attrs map[string]string, result map[string]any) {
	if len(attrs) == 0 {
		return
	}

	attrMap := make(map[string]string)

	for k, v := range attrs {
		if !strings.HasSuffix(k, "_key") {
			continue
		}

		idx := strings.TrimSuffix(k, "_key")

		if val, ok := attrs[idx+"_value"]; ok {
			attrMap[v] = val
		}
	}

	if len(attrMap) > 0 {
		result["Attributes"] = attrMap
	}
}

// flattenMessageAttributes converts MessageAttributes.entry.N.* form keys
// into a nested JSON map that matches the SNS PublishRequest wire shape:
//
//	MessageAttributes.entry.1.Name          = event_type
//	MessageAttributes.entry.1.Value.DataType    = String
//	MessageAttributes.entry.1.Value.StringValue = billing
//
// becomes:
//
//	{"MessageAttributes": {"event_type": {"DataType":"String","StringValue":"billing"}}}
//
// Binary attributes carry their base64 text in Value.BinaryValue.
func flattenMessageAttributes(data map[string]any) map[string]any {
	entries := make(map[string]*messageAttributeEntry) // keyed by index (e.g. "1")
	result := make(map[string]any)

	for key, value := range data {
		rest, isEntry := strings.CutPrefix(key, messageAttributesPrefix)
		idx, field, hasField := strings.Cut(rest, ".") // e.g. "1", "Value.DataType"

		if !isEntry || !hasField {
			result[key] = value

			continue
		}

		entry, ok := entries[idx]
		if !ok {
			entry = &messageAttributeEntry{}
			entries[idx] = entry
		}

		strValue, _ := value.(string)
		entry.set(field, strValue)
	}

	msgAttrs := make(map[string]map[string]string, len(entries))

	for _, entry := range entries {
		if entry.name != "" {
			msgAttrs[entry.name] = entry.attribute()
		}
	}

	if len(msgAttrs) > 0 {
		result["MessageAttributes"] = msgAttrs
	}

	return result
}

// messageAttributeEntry collects the fields of one MessageAttributes.entry.N group.
type messageAttributeEntry struct {
	name        string
	dataType    string
	stringValue string
	binaryValue string
}

func (e *messageAttributeEntry) set(field, value string) {
	switch field {
	case "Name":
		e.name = value
	case "Value.DataType":
		e.dataType = value
	case "Value.StringValue":
		e.stringValue = value
	case "Value.BinaryValue":
		e.binaryValue = value
	}
}

// attribute renders the entry as the JSON object the service handlers decode.
func (e *messageAttributeEntry) attribute() map[string]string {
	attr := make(map[string]string)

	if e.dataType != "" {
		attr["DataType"] = e.dataType
	}

	if e.stringValue != "" {
		attr["StringValue"] = e.stringValue
	}

	if e.binaryValue != "" {
		attr["BinaryValue"] = e.binaryValue
	}

	return attr
}

const ec2APIVersion = "2016-11-15"

// isEC2Request reports whether a Query request targets EC2.
func isEC2Request(svcID, version string) bool {
	return svcID == queryEC2 || version == ec2APIVersion
}

// writeQueryError writes an AWS Query protocol error response, in EC2's
// shape when ec2 is set.
func writeQueryError(w http.ResponseWriter, ec2 bool, code, message string) {
	writeQueryErrorStatus(w, ec2, http.StatusBadRequest, code, message)
}

// writeQueryErrorStatus is writeQueryError with a status other than 400.
func writeQueryErrorStatus(w http.ResponseWriter, ec2 bool, status int, code, message string) {
	requestID := uuid.New().String()

	w.Header().Set("Content-Type", "text/xml; charset=utf-8")
	w.Header().Set("x-amzn-RequestId", requestID)
	w.WriteHeader(status)
	_, _ = w.Write([]byte(xml.Header))

	if ec2 {
		_ = xml.NewEncoder(w).Encode(ec2QueryErrorResponse{
			Errors:    ec2QueryErrors{Error: ec2QueryError{Code: code, Message: message}},
			RequestID: requestID,
		})

		return
	}

	_ = xml.NewEncoder(w).Encode(queryErrorResponse{
		Error:     queryError{Type: "Sender", Code: code, Message: message},
		RequestID: requestID,
	})
}

type queryErrorResponse struct {
	XMLName   xml.Name   `xml:"ErrorResponse"`
	Error     queryError `xml:"Error"`
	RequestID string     `xml:"RequestId"`
}

type queryError struct {
	Type    string `xml:"Type"`
	Code    string `xml:"Code"`
	Message string `xml:"Message"`
}

type ec2QueryErrorResponse struct {
	XMLName   xml.Name       `xml:"Response"`
	Errors    ec2QueryErrors `xml:"Errors"`
	RequestID string         `xml:"RequestID"`
}

type ec2QueryErrors struct {
	Error ec2QueryError `xml:"Error"`
}

type ec2QueryError struct {
	Code    string `xml:"Code"`
	Message string `xml:"Message"`
}
