package rdsapi

import (
	"context"
	"encoding/xml"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
)

// Error codes are the wire codes AWS sends for the calls this package answers.
const (
	codeDBInstanceNotFound          = "DBInstanceNotFound"
	codeDBClusterNotFound           = "DBClusterNotFoundFault"
	codeInvalidParameterValue       = "InvalidParameterValue"
	codeInvalidParameterCombination = "InvalidParameterCombination"
	codeMissingParameter            = "MissingParameter"
)

// arnParts is the number of colon-separated parts in the ARN of a resource:
// arn:aws:rds:<region>:<account>:<type>:<id>.
const arnParts = 7

// resourceNameParam names the ARN of the resource in a call on tags.
const resourceNameParam = "ResourceName"

// Tag is a tag on a resource.
type Tag struct {
	Key   string
	Value string
}

// TagStore keeps the tags of resources named by ARN.
type TagStore interface {
	ListTagsForResource(ctx context.Context, arn string) ([]Tag, error)
	AddTagsToResource(ctx context.Context, arn string, tags []Tag) error
	RemoveTagsFromResource(ctx context.Context, arn string, keys []string) error
}

// TagCall answers a call on tags from store with the response to write as XML.
type TagCall func(r *http.Request, store TagStore, xmlns string) (any, error)

// ResourceTags returns the tag list of the DB instance, cluster or cluster
// snapshot arn names. find returns the ARN and the tag list of the resource of a
// type and identifier, or a nil list if there is none.
func ResourceTags(arn string, find func(resourceType, id string) (string, *[]Tag)) (*[]Tag, error) {
	parts := strings.SplitN(arn, ":", arnParts)
	if len(parts) != arnParts || !strings.HasPrefix(arn, arnPrefix) {
		return nil, codedError(codeInvalidParameterValue, "Invalid resource name: "+arn)
	}

	resourceType, id := parts[arnParts-2], parts[arnParts-1]

	code, kind := codeDBInstanceNotFound, "instance"

	switch resourceType {
	case ARNTypeInstance:
	case ARNTypeCluster:
		code, kind = codeDBClusterNotFound, "cluster"
	case ARNTypeClusterSnapshot:
		code, kind = CodeClusterSnapshotNotFound, "cluster snapshot"
	default:
		return nil, codedError(codeInvalidParameterValue, fmt.Sprintf("Unsupported resource type '%s' in resource name: %s", resourceType, arn))
	}

	found, tags := find(resourceType, id)
	// The ARN holds an identifier, which AWS matches without regard to case.
	if tags == nil || !strings.EqualFold(found, arn) {
		return nil, codedError(code, fmt.Sprintf("DB %s not found: %s", kind, id))
	}

	return tags, nil
}

// MergeTags returns current with added, which replace the values of the keys
// already there.
func MergeTags(current, added []Tag) []Tag {
	for _, tag := range added {
		if i := slices.IndexFunc(current, func(t Tag) bool { return t.Key == tag.Key }); i >= 0 {
			current[i].Value = tag.Value

			continue
		}

		current = append(current, tag)
	}

	return current
}

// DeleteTags returns current without the tags of keys. Keys that are not there
// are ignored.
func DeleteTags(current []Tag, keys []string) []Tag {
	return slices.DeleteFunc(current, func(t Tag) bool { return slices.Contains(keys, t.Key) })
}

// ListTags answers ListTagsForResource.
func ListTags(r *http.Request, store TagStore, xmlns string) (any, error) {
	req, err := readTagRequest(r)
	if err != nil {
		return nil, err
	}

	tags, err := store.ListTagsForResource(r.Context(), req.ResourceName)
	if err != nil {
		return nil, fmt.Errorf("failed to list tags: %w", err)
	}

	response := listTagsResponse{Xmlns: xmlns, RequestID: uuid.New().String()}
	response.TagList.Tags = tags

	return response, nil
}

// AddTags answers AddTagsToResource.
func AddTags(r *http.Request, store TagStore, xmlns string) (any, error) {
	req, err := readTagRequest(r)
	if err != nil {
		return nil, err
	}

	if len(req.Tags) == 0 {
		return nil, missingParameter("Tags")
	}

	if slices.ContainsFunc(req.Tags, func(t Tag) bool { return t.Key == "" }) {
		return nil, codedError(codeInvalidParameterValue, "Tag keys must not be empty.")
	}

	if err := store.AddTagsToResource(r.Context(), req.ResourceName, req.Tags); err != nil {
		return nil, fmt.Errorf("failed to add tags: %w", err)
	}

	return addTagsResponse{Xmlns: xmlns, RequestID: uuid.New().String()}, nil
}

// RemoveTags answers RemoveTagsFromResource.
func RemoveTags(r *http.Request, store TagStore, xmlns string) (any, error) {
	req, err := readTagRequest(r)
	if err != nil {
		return nil, err
	}

	if len(req.TagKeys) == 0 {
		return nil, missingParameter("TagKeys")
	}

	if err := store.RemoveTagsFromResource(r.Context(), req.ResourceName, req.TagKeys); err != nil {
		return nil, fmt.Errorf("failed to remove tags: %w", err)
	}

	return removeTagsResponse{Xmlns: xmlns, RequestID: uuid.New().String()}, nil
}

// tagRequest holds the parameters of the calls on tags.
type tagRequest struct {
	ResourceName string
	Tags         []Tag
	TagKeys      []string
}

// readTagRequest decodes a call on tags, all of which name a resource.
func readTagRequest(r *http.Request) (*tagRequest, error) {
	var req tagRequest
	if err := ReadQueryRequest(r, &req); err != nil {
		return nil, codedError(codeInvalidParameterValue, "Failed to parse request body")
	}

	if req.ResourceName == "" {
		return nil, missingParameter(resourceNameParam)
	}

	return &req, nil
}

func codedError(code, message string) error {
	return &service.CodedError{Code: code, Message: message}
}

func missingParameter(name string) error {
	return codedError(codeMissingParameter, missingParameterMessage(name))
}

func missingParameterMessage(name string) string {
	return "The request must contain the parameter " + name
}

type listTagsResponse struct {
	XMLName xml.Name `xml:"ListTagsForResourceResponse"`
	Xmlns   string   `xml:"xmlns,attr"`
	TagList struct {
		Tags []Tag `xml:"Tag"`
	} `xml:"ListTagsForResourceResult>TagList"`
	RequestID string `xml:"ResponseMetadata>RequestId"`
}

type addTagsResponse struct {
	XMLName   xml.Name `xml:"AddTagsToResourceResponse"`
	Xmlns     string   `xml:"xmlns,attr"`
	RequestID string   `xml:"ResponseMetadata>RequestId"`
}

type removeTagsResponse struct {
	XMLName   xml.Name `xml:"RemoveTagsFromResourceResponse"`
	Xmlns     string   `xml:"xmlns,attr"`
	RequestID string   `xml:"ResponseMetadata>RequestId"`
}
