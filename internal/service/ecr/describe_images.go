package ecr

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
)

// The media types that OCI lets a manifest leave out.
const (
	ociManifestMediaType = "application/vnd.oci.image.manifest.v1+json"
	ociIndexMediaType    = "application/vnd.oci.image.index.v1+json"
)

// maxImageIDs is the most imageIds that a request takes, and msgImageIDCount
// refuses a count outside 1 to maxImageIDs.
const (
	maxImageIDs     = 100
	msgImageIDCount = "imageIds must hold between 1 and %d identifiers"
)

// describeImagesListing scopes the tokens of DescribeImages.
const describeImagesListing = "DescribeImages"

// imageManifest is what ECR reads from a Docker or OCI manifest or index.
type imageManifest struct {
	MediaType    string               `json:"mediaType"`
	ArtifactType string               `json:"artifactType"`
	Config       *manifestDescriptor  `json:"config"`
	Layers       []manifestDescriptor `json:"layers"`
	Manifests    []manifestDescriptor `json:"manifests"`
	Subject      *manifestDescriptor  `json:"subject"`
}

// manifestDescriptor is the reference of a manifest to other content.
type manifestDescriptor struct {
	MediaType string `json:"mediaType"`
	Digest    string `json:"digest"`
	Size      int64  `json:"size"`
}

// parseManifest reads a stored manifest. One that is not a manifest, which
// PutImage does not refuse, has nothing to report.
func parseManifest(raw string) imageManifest {
	var manifest imageManifest
	if err := json.Unmarshal([]byte(raw), &manifest); err != nil {
		return imageManifest{}
	}

	return manifest
}

// impliedMediaType returns the media type that the content of a manifest or
// index implies, which OCI lets them leave unnamed.
func (m *imageManifest) impliedMediaType() string {
	switch {
	case m.Manifests != nil:
		return ociIndexMediaType
	case m.Config != nil:
		return ociManifestMediaType
	}

	return ""
}

// mediaType returns the media type of the image, whose manifest is the parsed
// one: what the manifest names, else what was given with it, else what its
// content implies.
func (img *Image) mediaType(manifest *imageManifest) string {
	return cmp.Or(manifest.MediaType, img.ManifestMediaType, manifest.impliedMediaType())
}

// artifactMediaType returns the artifactType of the manifest, or the media
// type of its config.
func (m *imageManifest) artifactMediaType() string {
	if m.ArtifactType != "" || m.Config == nil {
		return m.ArtifactType
	}

	return m.Config.MediaType
}

// size returns the bytes of the config and layers that the manifest declares.
// For an index it is that of its largest image, among those the repository
// holds.
func (rd *repositoryData) size(manifest *imageManifest) int64 {
	var size int64

	if manifest.Manifests != nil {
		for _, child := range manifest.Manifests {
			if img, ok := rd.Images[child.Digest]; ok {
				held := parseManifest(img.ImageManifest)
				size = max(size, rd.size(&held))
			}
		}

		return size
	}

	if manifest.Config != nil {
		size = manifest.Config.Size
	}

	for _, layer := range manifest.Layers {
		size += layer.Size
	}

	return size
}

// detail returns what DescribeImages reports of the image.
func (rd *repositoryData) detail(img *Image) ImageDetail {
	manifest := parseManifest(img.ImageManifest)
	detail := ImageDetail{
		RegistryID:             img.RegistryID,
		RepositoryName:         img.RepositoryName,
		ImageDigest:            img.ImageDigest,
		ImageTags:              slices.Clone(img.Tags),
		ImageSizeInBytes:       rd.size(&manifest),
		ImagePushedAt:          epochSeconds(img.PushedAt),
		ImageManifestMediaType: img.mediaType(&manifest),
		ArtifactMediaType:      manifest.artifactMediaType(),
		ImageStatus:            imageStatusActive,
	}

	if manifest.Subject != nil {
		detail.SubjectManifestDigest = manifest.Subject.Digest
	}

	return detail
}

// namedImages returns the images that the identifiers address, each once. One
// that addresses none is an ImageNotFoundException.
func (rd *repositoryData) namedImages(ids []ImageIdentifier) ([]*Image, error) {
	named := make(map[string]*Image, len(ids))

	for _, id := range ids {
		img, failure := rd.lookupImage(id)

		switch {
		case failure == nil:
			named[img.ImageDigest] = img
		case failure.FailureCode == failureMissingDigestAndTag:
			return nil, &ServiceError{Code: errInvalidParameter, Message: failure.FailureReason}
		default:
			return nil, &ServiceError{
				Code: errImageNotFound,
				Message: fmt.Sprintf("The image with imageId {imageDigest:'%s', imageTag:'%s'} does not exist "+
					"within the repository with name '%s' in the registry with id '%s'",
					cmp.Or(id.ImageDigest, "null"), cmp.Or(id.ImageTag, "null"),
					rd.Repository.RepositoryName, rd.Repository.RegistryID),
			}
		}
	}

	return slices.Collect(maps.Values(named)), nil
}

// describeFilter returns the tagStatus and imageStatus that the filter
// selects, which are ANY and ACTIVE without one.
func describeFilter(filter *DescribeImagesFilter) (tagStatus, imageStatus string, err error) {
	if filter == nil {
		filter = &DescribeImagesFilter{}
	}

	tagStatus, err = checkTagStatus(filter.TagStatus)
	if err != nil {
		return "", "", err
	}

	imageStatus, err = checkImageStatus(filter.ImageStatus)
	if err != nil {
		return "", "", err
	}

	return tagStatus, imageStatus, nil
}

// DescribeImages returns the details of the named images, or of a page of all
// images, newest first, among those that pass the filter.
func (s *MemoryStorage) DescribeImages(_ context.Context, req *DescribeImagesRequest, maxResults int32) ([]ImageDetail, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rd, exists := s.Repositories[req.RepositoryName]
	if !exists {
		return nil, "", &ServiceError{Code: errRepositoryNotFound, Message: msgRepositoryNotExist}
	}

	tagStatus, imageStatus, err := describeFilter(req.Filter)
	if err != nil {
		return nil, "", err
	}

	images := slices.Collect(maps.Values(rd.Images))

	if req.ImageIDs != nil {
		if images, err = rd.namedImages(req.ImageIDs); err != nil {
			return nil, "", err
		}
	}

	var entries []imageEntry

	for _, img := range images {
		if matchesImageStatus(imageStatus) && matchesTagStatus(tagStatus, len(img.Tags) > 0) {
			entries = append(entries, imageEntry{image: img})
		}
	}

	slices.SortFunc(entries, compareEntries)

	listing := []string{describeImagesListing, req.RepositoryName, tagStatus, imageStatus}
	start := 0

	if req.NextToken != "" {
		after, err := decodeToken(req.NextToken, listing...)
		if err != nil {
			return nil, "", err
		}

		start = imagesStartIndex(entries, after)
	}

	// Named images are all returned: they cannot be paged.
	end := len(entries)
	if req.ImageIDs == nil {
		end = min(end, start+int(cmp.Or(maxResults, defaultPageSize)))
	}

	details := make([]ImageDetail, 0, end-start)
	for _, entry := range entries[start:end] {
		details = append(details, rd.detail(entry.image))
	}

	var next string
	if end < len(entries) {
		next = encodeToken(imagesToken(entries[end-1]), listing...)
	}

	return details, next, nil
}

// DescribeImages handles the DescribeImages API.
func (s *Service) DescribeImages(w http.ResponseWriter, r *http.Request) {
	var req DescribeImagesRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, "ValidationException", "Invalid request body", http.StatusBadRequest)

		return
	}

	maxResults, ok := pageSize(w, req.MaxResults)
	if !ok {
		return
	}

	if req.ImageIDs != nil {
		if len(req.ImageIDs) == 0 || len(req.ImageIDs) > maxImageIDs {
			writeError(w, errInvalidParameter, fmt.Sprintf(msgImageIDCount, maxImageIDs), http.StatusBadRequest)

			return
		}

		if req.MaxResults != nil || req.NextToken != "" {
			writeError(w, errInvalidParameter,
				"maxResults and nextToken cannot be used with imageIds", http.StatusBadRequest)

			return
		}
	}

	details, next, err := s.storage.DescribeImages(r.Context(), &req, maxResults)
	if err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &DescribeImagesResponse{ImageDetails: details, NextToken: next})
}
