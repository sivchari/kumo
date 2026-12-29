package ec2

import (
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

// tagCreated puts the TagSpecifications of resourceType, an AWS
// TagSpecifications.ResourceType value, on the just-created resource and returns
// them, or writes the error response and returns false.
//
// The Storage.Create* methods return a copy of the resource, so the caller adds
// the returned tags to its response.
func (s *Service) tagCreated(w http.ResponseWriter, r *http.Request, resourceID, resourceType string) ([]Tag, bool) {
	if err := r.ParseForm(); err != nil {
		writeError(w, errInvalidParameter, "Failed to parse request body", http.StatusBadRequest)

		return nil, false
	}

	tags := parseTagSpecificationsForResourceType(r.Form, resourceType)
	if len(tags) == 0 {
		return nil, true
	}

	if err := s.storage.CreateTags(r.Context(), []string{resourceID}, tags); err != nil {
		handleError(w, err)

		return nil, false
	}

	return tags, true
}

// CreateTags handles the CreateTags action.
func (s *Service) CreateTags(w http.ResponseWriter, r *http.Request) {
	resources, tags, err := readTagRequestForm(r)
	if err != nil {
		writeError(w, errInvalidParameter, err.Error(), http.StatusBadRequest)

		return
	}

	if !requireEC2Parameter(w, len(resources) == 0, "ResourceId") {
		return
	}

	if !requireEC2Parameter(w, len(tags) == 0, "Tag") {
		return
	}

	if err := s.storage.CreateTags(r.Context(), resources, tags); err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, XMLCreateTagsResponse{
		Xmlns:     ec2XMLNS,
		RequestID: uuid.New().String(),
		Return:    true,
	})
}

// DeleteTags handles the DeleteTags action.
func (s *Service) DeleteTags(w http.ResponseWriter, r *http.Request) {
	resources, _, err := readTagRequestForm(r)
	if err != nil {
		writeError(w, errInvalidParameter, err.Error(), http.StatusBadRequest)

		return
	}

	if !requireEC2Parameter(w, len(resources) == 0, "ResourceId") {
		return
	}

	if err := s.storage.DeleteTags(r.Context(), resources, parseTagDeletionsFromForm(r.Form)); err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, XMLDeleteTagsResponse{
		Xmlns:     ec2XMLNS,
		RequestID: uuid.New().String(),
		Return:    true,
	})
}

// DescribeTags handles the DescribeTags action. It honours Filter.N, MaxResults
// and NextToken.
func (s *Service) DescribeTags(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	page, err := parseCappedPageRequest(r.Form, minDescribeMaxResults, maxPageResults)
	if err != nil {
		handleError(w, err)

		return
	}

	descriptions, err := s.storage.DescribeTags(r.Context(), parseFiltersFromForm(r.Form))
	if err != nil {
		handleError(w, err)

		return
	}

	descriptions, next, err := paginate(descriptions, tagDescriptionKey, page)
	if err != nil {
		handleError(w, err)

		return
	}

	items := make([]XMLTagDescription, 0, len(descriptions))
	for _, d := range descriptions {
		items = append(items, XMLTagDescription(d))
	}

	writeEC2XMLResponse(w, XMLDescribeTagsResponse{
		Xmlns:     ec2XMLNS,
		RequestID: uuid.New().String(),
		TagSet:    XMLTagDescriptionSet{Items: items},
		NextToken: next,
	})
}

// readTagRequestForm extracts ResourceId.N and Tag.N.Key/Value pairs from the
// already-parsed AWS Query form. The Query dispatcher calls ParseForm before
// dispatch, but ParseForm is idempotent, so calling it again is safe.
func readTagRequestForm(r *http.Request) ([]string, []Tag, error) {
	if err := r.ParseForm(); err != nil {
		return nil, nil, fmt.Errorf("failed to parse form: %w", err)
	}

	resources := parseIndexedListFromForm(r.Form, "ResourceId")
	tags := parseTagsFromForm(r.Form, "Tag")

	return resources, tags, nil
}

// parseTagsFromForm reads "<prefix>.N.Key" and "<prefix>.N.Value" pairs.
// A missing Value is treated as empty string.
func parseTagsFromForm(form map[string][]string, prefix string) []Tag {
	keysByIdx := make(map[int]string)
	valsByIdx := make(map[int]string)

	for key, values := range form {
		suffix, ok := strings.CutPrefix(key, prefix+".")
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

		switch suffix[dot+1:] {
		case "Key":
			keysByIdx[n] = values[0]
		case "Value":
			valsByIdx[n] = values[0]
		}
	}

	indexes := make([]int, 0, len(keysByIdx))
	for n := range keysByIdx {
		indexes = append(indexes, n)
	}

	sort.Ints(indexes)

	tags := make([]Tag, 0, len(indexes))
	for _, n := range indexes {
		tags = append(tags, Tag{Key: keysByIdx[n], Value: valsByIdx[n]})
	}

	return tags
}

// parseTagDeletionsFromForm reads the tags DeleteTags names. Unlike a tag to
// create, one without a Value parameter differs from one with an empty value.
func parseTagDeletionsFromForm(form map[string][]string) []Tag {
	var tags []Tag

	for _, g := range indexedGroups(form, "Tag") {
		key, ok := g["Key"]
		if !ok {
			continue
		}

		value, valued := g["Value"]
		tags = append(tags, Tag{Key: key, Value: value, AnyValue: !valued})
	}

	return tags
}

// parseTagSpecificationsForResourceType returns the tags that the
// TagSpecification.N entries give resourceType (e.g. "vpc", "subnet"), those of
// the lowest N that has any, or nil.
//
// N and the M of Tag.M are numbers the client picks, so they order entries and
// never size anything.
func parseTagSpecificationsForResourceType(form map[string][]string, resourceType string) []Tag {
	for _, spec := range indexedGroups(form, "TagSpecification") {
		if spec["ResourceType"] != resourceType {
			continue
		}

		if tags := parseTagsFromForm(groupValues(spec), "Tag"); len(tags) > 0 {
			return tags
		}
	}

	return nil
}
