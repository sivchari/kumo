package ecr

import (
	"maps"
	"regexp"
	"slices"
)

// Failure codes of BatchGetImage and BatchDeleteImage.
const (
	failureImageNotFound       = "ImageNotFound"
	failureInvalidImageDigest  = "InvalidImageDigest"
	failureMissingDigestAndTag = "MissingDigestAndTag"
	failureTagMismatch         = "ImageTagDoesNotMatchDigest"
)

// imageDigestPattern is the form of an image digest: an algorithm, a colon and
// hexadecimal digits.
var imageDigestPattern = regexp.MustCompile(`^[a-zA-Z0-9\-_+.]+:[a-fA-F0-9]+$`)

// addTag gives the image a tag, keeping Tags sorted.
func (img *Image) addTag(tag string) {
	if i, found := slices.BinarySearch(img.Tags, tag); !found {
		img.Tags = slices.Insert(img.Tags, i, tag)
		img.recordFirstTag()
	}
}

// removeTag takes a tag away from the image.
func (img *Image) removeTag(tag string) {
	img.Tags = slices.DeleteFunc(img.Tags, func(t string) bool { return t == tag })
	img.recordFirstTag()
}

// recordFirstTag sets the ImageID of a stored image, which versions that kept
// one tag an image read from a snapshot. They fail on an image without one.
func (img *Image) recordFirstTag() {
	img.ImageID = &ImageIdentifier{ImageDigest: img.ImageDigest}
	if len(img.Tags) > 0 {
		img.ImageID.ImageTag = img.Tags[0]
	}
}

// identifiers returns one identifier for each tag of the image, or its digest
// alone if it has none.
func (img *Image) identifiers() []ImageIdentifier {
	if len(img.Tags) == 0 {
		return []ImageIdentifier{{ImageDigest: img.ImageDigest}}
	}

	ids := make([]ImageIdentifier, len(img.Tags))
	for i, tag := range img.Tags {
		ids[i] = ImageIdentifier{ImageDigest: img.ImageDigest, ImageTag: tag}
	}

	return ids
}

// addressedBy returns a copy of the image as the response to a request naming
// tag shows it. It shares no mutable state with the stored image.
func (img *Image) addressedBy(tag string) *Image {
	response := *img
	response.ImageID = &ImageIdentifier{ImageDigest: img.ImageDigest, ImageTag: tag}
	response.Tags = nil

	return &response
}

// imageByTag returns the image that has the tag, or nil.
func (rd *repositoryData) imageByTag(tag string) *Image {
	for _, img := range rd.Images {
		if slices.Contains(img.Tags, tag) {
			return img
		}
	}

	return nil
}

// lookupImage returns the image that id addresses, or the failure to report
// for id. A digest and a tag have to address the same image.
func (rd *repositoryData) lookupImage(id ImageIdentifier) (*Image, *ImageFailure) {
	fail := func(code, reason string) (*Image, *ImageFailure) {
		return nil, &ImageFailure{ImageID: &id, FailureCode: code, FailureReason: reason}
	}

	if id.ImageDigest == "" && id.ImageTag == "" {
		return fail(failureMissingDigestAndTag, "Invalid request parameters: both tag and digest cannot be null")
	}

	if id.ImageDigest != "" && !imageDigestPattern.MatchString(id.ImageDigest) {
		return fail(failureInvalidImageDigest,
			"Invalid request parameters: image digest should satisfy the regex '[a-zA-Z0-9-_+.]+:[a-fA-F0-9]+'")
	}

	tagged := rd.imageByTag(id.ImageTag)

	img := tagged
	if id.ImageDigest != "" {
		img = rd.Images[id.ImageDigest]
	}

	switch {
	case img == nil || (id.ImageTag != "" && tagged == nil):
		return fail(failureImageNotFound, "Requested image not found")
	case id.ImageTag != "" && tagged != img:
		return fail(failureTagMismatch, "Invalid request parameters: given tag does not map to the given digest")
	}

	return img, nil
}

// adoptSingleTags moves the tags of a snapshot that kept one tag an image into
// Tags. Such a snapshot may give one tag to several images, of which the most
// recently pushed one keeps it.
func (rd *repositoryData) adoptSingleTags() {
	for _, img := range slices.SortedFunc(maps.Values(rd.Images), compareImages) {
		if img.ImageID == nil || len(img.Tags) > 0 {
			continue
		}

		if tag := img.ImageID.ImageTag; tag != "" && rd.imageByTag(tag) == nil {
			img.addTag(tag)
		}

		// An image that lost its tag to a newer one must not claim it again.
		img.recordFirstTag()
	}
}
