package ecr

import (
	"cmp"
	"slices"
	"strings"
)

// The tagStatus values of a ListImages or DescribeImages filter.
const (
	tagStatusAny      = "ANY"
	tagStatusTagged   = "TAGGED"
	tagStatusUntagged = "UNTAGGED"
)

// The imageStatus values of those filters. kumo archives no image, so every
// image is ACTIVE.
const (
	imageStatusActive     = "ACTIVE"
	imageStatusArchived   = "ARCHIVED"
	imageStatusActivating = "ACTIVATING"
	imageStatusAny        = "ANY"
)

// checkImageStatus returns the imageStatus of a filter, ACTIVE when it names
// none, and refuses an unknown one.
func checkImageStatus(requested string) (string, error) {
	status := cmp.Or(requested, imageStatusActive)
	if !slices.Contains([]string{imageStatusActive, imageStatusArchived, imageStatusActivating, imageStatusAny}, status) {
		return "", &ServiceError{Code: errInvalidParameter, Message: "The imageStatus filter is invalid."}
	}

	return status, nil
}

// matchesImageStatus reports whether the images pass the imageStatus filter.
func matchesImageStatus(status string) bool {
	return status == imageStatusActive || status == imageStatusAny
}

// listCursor returns the tagStatus that the filters select and the key that
// nextToken continues after. A token starts with the tagStatus of its listing;
// listCursor refuses one of another listing, and an unknown tagStatus.
func listCursor(nextToken string, filters []ListImagesFilter) (status, after string, err error) {
	var requested string
	for _, filter := range filters {
		requested = cmp.Or(filter.TagStatus, requested)
	}

	status, err = checkTagStatus(requested)
	if err != nil {
		return "", "", err
	}

	after, ok := strings.CutPrefix(nextToken, status+"/")
	if nextToken != "" && !ok {
		return "", "", &ServiceError{Code: errInvalidParameter, Message: msgInvalidNextToken}
	}

	return status, after, nil
}

// checkTagStatus returns the tagStatus of a filter, ANY when it names none,
// and refuses an unknown one.
func checkTagStatus(requested string) (string, error) {
	status := cmp.Or(requested, tagStatusAny)
	if status != tagStatusAny && status != tagStatusTagged && status != tagStatusUntagged {
		return "", &ServiceError{Code: errInvalidParameter, Message: "The tagStatus filter is invalid."}
	}

	return status, nil
}

// matchesTagStatus reports whether something with or without a tag passes the
// tagStatus filter.
func matchesTagStatus(status string, tagged bool) bool {
	return status == tagStatusAny || (status == tagStatusTagged) == tagged
}

// entries returns the entries of ListImages that pass the tagStatus filter, in
// the order they are listed.
func (rd *repositoryData) entries(status string) []imageEntry {
	entries := make([]imageEntry, 0, len(rd.Images))

	for _, img := range rd.Images {
		for _, id := range img.identifiers() {
			if matchesTagStatus(status, id.ImageTag != "") {
				entries = append(entries, imageEntry{image: img, id: id})
			}
		}
	}

	slices.SortFunc(entries, compareEntries)

	return entries
}
