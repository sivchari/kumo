package ecr

// failureImageReferenced is the failure code of deleting an image that an index
// names.
const failureImageReferenced = "ImageReferencedByManifestList"

// checkReferences refuses an index that names an image the repository lacks.
func (rd *repositoryData) checkReferences(manifest string) error {
	for _, child := range parseManifest(manifest).Manifests {
		if rd.Images[child.Digest] == nil {
			return &ServiceError{
				Code:    errImagesNotReferenced,
				Message: "The manifest list is referencing an image that does not exist.",
			}
		}
	}

	return nil
}

// removedBy returns the digests of the images that removing ids would delete:
// those named by digest and those that lose every tag.
func (rd *repositoryData) removedBy(ids []ImageIdentifier) map[string]bool {
	removed := map[string]bool{}
	untagged := map[string]map[string]bool{}

	for _, id := range ids {
		img, failure := rd.lookupImage(id)

		switch {
		case failure != nil:
		case id.ImageDigest != "":
			removed[img.ImageDigest] = true
		default:
			if untagged[img.ImageDigest] == nil {
				untagged[img.ImageDigest] = map[string]bool{}
			}

			untagged[img.ImageDigest][id.ImageTag] = true

			if len(untagged[img.ImageDigest]) == len(img.Tags) {
				removed[img.ImageDigest] = true
			}
		}
	}

	return removed
}

// keptByIndex returns the digests of the images that removing ids would delete
// while an index that stays still names them. The order of ids does not matter,
// and a request that removes an index with its images keeps none.
func (rd *repositoryData) keptByIndex(ids []ImageIdentifier) map[string]bool {
	return rd.keepReferenced(rd.removedBy(ids))
}

// keepReferenced takes out of removed, and returns, the digests of the images
// that an index which stays still names.
func (rd *repositoryData) keepReferenced(removed map[string]bool) map[string]bool {
	kept := map[string]bool{}

	// An image that is kept keeps those it names, so repeat until none changes.
	for changed := true; changed; {
		changed = false

		for digest, img := range rd.Images {
			if removed[digest] {
				continue
			}

			for _, child := range parseManifest(img.ImageManifest).Manifests {
				if removed[child.Digest] {
					kept[child.Digest] = true
					changed = true

					delete(removed, child.Digest)
				}
			}
		}
	}

	return kept
}
