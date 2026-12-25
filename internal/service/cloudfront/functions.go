package cloudfront

import (
	"encoding/xml"
	"maps"
	"slices"
	"time"
)

// FunctionStageDevelopment / FunctionStageLive are the two stages real
// CloudFront exposes. ListFunctions / GetFunction / DescribeFunction /
// TestFunction all accept Stage as a query parameter.
const (
	FunctionStageDevelopment = "DEVELOPMENT"
	FunctionStageLive        = "LIVE"
)

const (
	functionRuntimeJS1 = "cloudfront-js-1.0"
	functionRuntimeJS2 = "cloudfront-js-2.0"
)

// A function is UNPUBLISHED until it has a LIVE stage, UNASSOCIATED while
// no cache behavior runs it, and DEPLOYED once one does. Like distributions,
// kumo reports the settled status right away.
const (
	functionStatusUnpublished  = "UNPUBLISHED"
	functionStatusUnassociated = "UNASSOCIATED"
	functionStatusDeployed     = "DEPLOYED"
)

const (
	errNoSuchFunctionExists       = "NoSuchFunctionExists"
	errFunctionAlreadyExists      = "FunctionAlreadyExists"
	errFunctionInUse              = "FunctionInUse"
	errFunctionSizeLimitExceeded  = "FunctionSizeLimitExceeded"
	errInvalidFunctionAssociation = "InvalidFunctionAssociation"
)

// The event types a cache behavior can run a CloudFront function on.
const (
	eventTypeViewerRequest  = "viewer-request"
	eventTypeViewerResponse = "viewer-response"
)

// Function is the in-memory representation of a CloudFront Function. A
// function exists in two parallel stages — DEVELOPMENT (the most recent
// edit, always present) and LIVE (the copy PublishFunction made, which cache
// behaviors run).
type Function struct {
	Name        string                      `json:"name"`
	ARN         string                      `json:"arn"`
	CreatedTime time.Time                   `json:"createdTime"`
	Stages      map[string]*FunctionVersion `json:"stages"`
	Tags        map[string]string           `json:"tags,omitempty"`

	// Status is derived from the stages and the cache behaviors when the
	// function is read; it is not stored.
	Status string `json:"-"`
}

// FunctionVersion is a function at one stage. Real CloudFront takes the
// FunctionCode bytes verbatim (decoded from base64); kumo stores the
// decoded form.
type FunctionVersion struct {
	Runtime          string    `json:"runtime"`
	Comment          string    `json:"comment"`
	Code             []byte    `json:"code"`
	ETag             string    `json:"etag"`
	LastModifiedTime time.Time `json:"lastModifiedTime"`
}

// ListedFunction is an entry of ListFunctions: a function at one of its
// stages.
type ListedFunction struct {
	*Function

	Stage string
}

// FunctionSource is what CreateFunction and UpdateFunction write to the
// DEVELOPMENT stage.
type FunctionSource struct {
	Runtime string
	Comment string
	Code    []byte
}

func (f *Function) clone() *Function {
	out := *f

	out.Stages = make(map[string]*FunctionVersion, len(f.Stages))

	for stage, v := range f.Stages {
		cp := *v
		cp.Code = slices.Clone(v.Code)
		out.Stages[stage] = &cp
	}

	out.Tags = maps.Clone(f.Tags)

	return &out
}

// cloneSummary copies f without its code and tags, which a function
// summary does not carry.
func (f *Function) cloneSummary() *Function {
	out := *f

	out.Stages = make(map[string]*FunctionVersion, len(f.Stages))

	for stage, v := range f.Stages {
		cp := *v
		cp.Code = nil
		out.Stages[stage] = &cp
	}

	out.Tags = nil

	return &out
}

// xmlCreateFunctionRequest is the request body shape for CreateFunction
// (POST /function).
type xmlCreateFunctionRequest struct {
	XMLName        xml.Name                `xml:"CreateFunctionRequest"`
	Name           string                  `xml:"Name"`
	FunctionConfig *xmlFunctionConfigInput `xml:"FunctionConfig"`
	FunctionCode   string                  `xml:"FunctionCode"`
	Tags           *TagsXML                `xml:"Tags"`
}

// xmlUpdateFunctionRequest is the request body for UpdateFunction
// (PUT /function/{Name}); the name travels in the path.
type xmlUpdateFunctionRequest struct {
	XMLName        xml.Name                `xml:"UpdateFunctionRequest"`
	FunctionConfig *xmlFunctionConfigInput `xml:"FunctionConfig"`
	FunctionCode   string                  `xml:"FunctionCode"`
}

// xmlFunctionConfigInput is FunctionConfig as a request carries it. The
// pointers tell a missing element, which the API model does not allow,
// from an empty one, which it does for Comment. KeyValueStoreARNs is read
// only to reject it: kumo has no key value stores.
type xmlFunctionConfigInput struct {
	Comment           *string  `xml:"Comment"`
	Runtime           *string  `xml:"Runtime"`
	KeyValueStoreARNs []string `xml:"KeyValueStoreAssociations>Items>KeyValueStoreAssociation>KeyValueStoreARN"`
}

type xmlFunctionConfig struct {
	Comment string `xml:"Comment"`
	Runtime string `xml:"Runtime"`
}

// xmlFunctionSummary is the AWS wire shape for a function. It is
// returned from Create / Describe / List / Update / Publish / Test.
type xmlFunctionSummary struct {
	XMLName          xml.Name            `xml:"FunctionSummary"`
	Xmlns            string              `xml:"xmlns,attr,omitempty"`
	Name             string              `xml:"Name"`
	Status           string              `xml:"Status"`
	FunctionConfig   xmlFunctionConfig   `xml:"FunctionConfig"`
	FunctionMetadata xmlFunctionMetadata `xml:"FunctionMetadata"`
}

type xmlFunctionMetadata struct {
	FunctionARN      string `xml:"FunctionARN"`
	Stage            string `xml:"Stage"`
	CreatedTime      string `xml:"CreatedTime"`
	LastModifiedTime string `xml:"LastModifiedTime"`
}

// xmlListFunctionsResult is the root body for ListFunctions. AWS uses a
// FunctionList element with a list of FunctionSummary children.
type xmlListFunctionsResult struct {
	XMLName    xml.Name             `xml:"FunctionList"`
	Xmlns      string               `xml:"xmlns,attr,omitempty"`
	NextMarker string               `xml:"NextMarker,omitempty"`
	MaxItems   int                  `xml:"MaxItems"`
	Quantity   int                  `xml:"Quantity"`
	Items      []xmlFunctionSummary `xml:"Items>FunctionSummary"`
}

// xmlTestFunctionRequest is the body shape for TestFunction. EventObject
// is a base64-encoded JSON event (the same JSON CloudFront passes to
// the function at the edge); Stage is the stage to run against.
type xmlTestFunctionRequest struct {
	XMLName     xml.Name `xml:"TestFunctionRequest"`
	Stage       string   `xml:"Stage"`
	EventObject *string  `xml:"EventObject"`
}

// xmlTestResult is the response body of TestFunction. CloudFront returns
// an empty FunctionErrorMessage when the function succeeded.
type xmlTestResult struct {
	XMLName               xml.Name           `xml:"TestResult"`
	Xmlns                 string             `xml:"xmlns,attr,omitempty"`
	FunctionSummary       xmlFunctionSummary `xml:"FunctionSummary"`
	ComputeUtilization    string             `xml:"ComputeUtilization"`
	FunctionExecutionLogs xmlFunctionLogList `xml:"FunctionExecutionLogs"`
	FunctionErrorMessage  string             `xml:"FunctionErrorMessage"`
	FunctionOutput        string             `xml:"FunctionOutput,omitempty"`
}

// xmlFunctionLogList is FunctionExecutionLogs, a plain list of strings
// whose elements are named member.
type xmlFunctionLogList struct {
	Items []string `xml:"member"`
}
