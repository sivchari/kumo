package ecr

import (
	"cmp"
	"slices"
	"strings"
)

// The tagStatus values of a ListImages filter.
const (
	tagStatusAny      = "ANY"
	tagStatusTagged   = "TAGGED"
	tagStatusUntagged = "UNTAGGED"
)

// listCursor returns the tagStatus that the filters select and the key that
// nextToken continues after. A token starts with the tagStatus of its listing;
// listCursor refuses one of another listing, and an unknown tagStatus.
func listCursor(nextToken string, filters []ListImagesFilter) (status, after string, err error) {
	status = tagStatusAny
	for _, filter := range filters {
		status = cmp.Or(filter.TagStatus, status)
	}

	if status != tagStatusAny && status != tagStatusTagged && status != tagStatusUntagged {
		return "", "", &ServiceError{Code: errInvalidParameter, Message: "The tagStatus filter is invalid."}
	}

	after, ok := strings.CutPrefix(nextToken, status+"/")
	if nextToken != "" && !ok {
		return "", "", &ServiceError{Code: errInvalidParameter, Message: "The nextToken is invalid."}
	}

	return status, after, nil
}

// entries returns the entries of ListImages that pass the tagStatus filter, in
// the order they are listed.
func (rd *repositoryData) entries(status string) []imageEntry {
	entries := make([]imageEntry, 0, len(rd.Images))

	for _, img := range rd.Images {
		for _, id := range img.identifiers() {
			if status == tagStatusAny || (status == tagStatusTagged) == (id.ImageTag != "") {
				entries = append(entries, imageEntry{image: img, id: id})
			}
		}
	}

	slices.SortFunc(entries, compareEntries)

	return entries
}
